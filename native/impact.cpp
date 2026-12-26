#include "host.hpp"

namespace aemcp {
namespace {
// One bounded main-thread read. Expression text goes to the local parser only.
// Never ask for a property's value: a value read could evaluate the expression.
struct Inspector {
    Host& h;
    int remaining = 50000, skipped = 0;
    size_t expressionBytes = 0;
    bool truncated = false;

    void visit(AEGP_StreamRefH stream, const std::string& path, int depth, Json& out) {
        AEGP_StreamGroupingType kind{};
        AE(h.dynamic->AEGP_GetStreamGroupingType(stream, &kind));
        if (kind == AEGP_StreamGroupingType_LEAF) {
            A_Boolean varies{}, enabled{};
            AE(h.streams->AEGP_CanVaryOverTime(stream, &varies));
            if (!varies) return;
            AE(h.streams->AEGP_GetExpressionState(h.id, stream, &enabled));
            AEGP_MemHandle body{};
            AE(h.streams->AEGP_GetExpression(h.id, stream, &body));
            auto text = h.read(body);
            if (text.empty()) {
                if (enabled) ++skipped;
                return;
            }
            expressionBytes += text.size() + path.size();
            if (expressionBytes > 1024 * 1024) {
                truncated = true;
                return;
            }
            out.push_back({{"path", path}, {"enabled", bool(enabled)}, {"text", std::move(text)}});
            return;
        }
        if (depth >= 32 || kind == AEGP_StreamGroupingType_NONE) { ++skipped; return; }
        A_long count{};
        AE(h.dynamic->AEGP_GetNumStreamsInGroup(stream, &count));
        for (A_long i = 0; i < count && !truncated; ++i) {
            if (remaining-- <= 0) { truncated = true; break; }
            AEGP_StreamRefH child{};
            try {
                AE(h.dynamic->AEGP_GetNewStreamRefByIndex(h.id, stream, i, &child));
                Cleanup release{[&] { h.streams->AEGP_DisposeStream(child); }};
                A_char name[AEGP_MAX_STREAM_MATCH_NAME_SIZE]{};
                AE(h.dynamic->AEGP_GetMatchName(child, name));
                auto next = path.empty() ? std::string(name) : path + "/" + name;
                if (kind == AEGP_StreamGroupingType_INDEXED_GROUP)
                    next += "[" + std::to_string(i + 1) + "]";
                visit(child, next, depth + 1, out);
            } catch (const std::runtime_error&) {
                ++skipped;
            }
        }
    }

    void inspect(AEGP_LayerH layer, Json& row) {
        if (truncated) return;
        Json expressions = Json::array();
        AEGP_StreamRefH root{};
        try {
            AE(h.dynamic->AEGP_GetNewStreamRefForLayer(h.id, layer, &root));
            Cleanup release{[&] { h.streams->AEGP_DisposeStream(root); }};
            visit(root, "", 0, expressions);
        } catch (const std::runtime_error&) {
            ++skipped;
        }
        if (!expressions.empty()) row["expressions"] = std::move(expressions);
    }
};
} // namespace

Json Host::impactSnapshot() {
    const auto stamp = renderStamp();
    Json list = Json::array();
    Inspector scan{*this};
    AEGP_ItemH item{};
    int total = 0;
    AE(items->AEGP_GetFirstProjItem(project, &item));
    while (item) {
        AEGP_ItemType type{};
        AE(items->AEGP_GetItemType(item, &type));
        if (type == AEGP_ItemType_COMP) {
            auto c = compFrom(item);
            if (list.size() >= 512 || c.count > 5000 - total)
                throw std::runtime_error("Impact scan exceeds 512 compositions or 5000 layers. Use ae_dependencies for source links.");
            total += c.count;
            AEGP_MemHandle name{};
            AE(items->AEGP_GetItemName(id, item, &name));
            Json comp = {{"id", c.id}, {"name", read(name)}, {"layers", Json::array()}};
            for (A_long i = 0; i < c.count; ++i) {
                AEGP_LayerH h{}, parent{};
                AE(layer->AEGP_GetCompLayerByIndex(c.handle, i, &h));
                AEGP_MemHandle label{}, sourceName{};
                AE(layer->AEGP_GetLayerName(id, h, &label, &sourceName));
                auto title = read(label);
                auto original = read(sourceName);
                Json row = {{"id", layerID(h)}, {"name", title.empty() ? original : title}};
                AE(layer->AEGP_GetLayerParent(h, &parent));
                if (parent) row["parent"] = layerID(parent);
                A_Boolean matte{};
                AE(layer->AEGP_DoesLayerHaveTrackMatte(h, &matte));
                // LayerSuite8 cannot identify arbitrary matte sources on newer hosts.
                if (matte) row["matte"] = true;
                AEGP_ObjectType kind{};
                AE(layer->AEGP_GetLayerObjectType(h, &kind));
                if (kind == AEGP_ObjectType_AV) {
                    AEGP_ItemH source{};
                    AE(layer->AEGP_GetLayerSourceItem(h, &source));
                    if (source) {
                        AEGP_ItemType sourceType{};
                        AE(items->AEGP_GetItemType(source, &sourceType));
                        if (sourceType == AEGP_ItemType_COMP) {
                            A_long key{};
                            AE(items->AEGP_GetItemID(source, &key));
                            row["source"] = key;
                        }
                    }
                }
                scan.inspect(h, row);
                comp["layers"].push_back(std::move(row));
            }
            list.push_back(std::move(comp));
        }
        AE(items->AEGP_GetNextProjItem(project, item, &item));
    }
    if (stamp != renderStamp()) throw std::runtime_error("Project changed during impact scan. Scan again.");
    return {{"project", address}, {"renderStamp", stamp}, {"comps", std::move(list)},
            {"skipped", scan.skipped}, {"truncated", scan.truncated}};
}
} // namespace aemcp
