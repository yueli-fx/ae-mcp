#include "host.hpp"
#include <map>
#include <set>

namespace aemcp {
namespace {
struct Link {
    A_long comp, source;
    AEGP_LayerH layer;
};
} // namespace

Json Host::dependencies(const Comp& c, const Json& args, Json* focus) {
    // Build from native source handles, never layer names or expression text.
    // Keep every use (including duplicates within one parent). Read names and
    // flags only for the returned page or the few examples in the focus view.
    std::map<A_long, AEGP_ItemH> nodes;
    std::vector<Link> links;
    std::map<A_long, std::vector<size_t>> inputs, users;
    AEGP_ItemH item{};
    AE(items->AEGP_GetFirstProjItem(project, &item));
    while (item) {
        AEGP_ItemType type{};
        AE(items->AEGP_GetItemType(item, &type));
        if (type == AEGP_ItemType_COMP) {
            AEGP_CompH comp{};
            A_long parent{}, count{};
            AE(items->AEGP_GetItemID(item, &parent));
            nodes[parent] = item;
            AE(comps->AEGP_GetCompFromItem(item, &comp));
            AE(layer->AEGP_GetCompNumLayers(comp, &count));
            for (A_long i = 0; i < count; ++i) {
                AEGP_LayerH h{};
                AEGP_ObjectType kind{};
                AE(layer->AEGP_GetCompLayerByIndex(comp, i, &h));
                AE(layer->AEGP_GetLayerObjectType(h, &kind));
                if (kind != AEGP_ObjectType_AV) continue;
                AEGP_ItemH source{};
                AE(layer->AEGP_GetLayerSourceItem(h, &source));
                if (!source) continue;
                A_long child{};
                AE(items->AEGP_GetItemID(source, &child));
                nodes[child] = source;
                inputs[parent].push_back(links.size());
                users[child].push_back(links.size());
                links.push_back({parent, child, h});
            }
        }
        AE(items->AEGP_GetNextProjItem(project, item, &item));
    }
    auto title = [&](A_long key) {
        AEGP_MemHandle name{};
        AE(items->AEGP_GetItemName(id, nodes.at(key), &name));
        return read(name);
    };
    auto usage = [&](A_long key) {
        const auto& references = users[key];
        Json result = {{"count", references.size()}, {"examples", Json::array()}};
        for (auto index : references) {
            const auto& ref = links[index];
            result["examples"].push_back({{"compId", ref.comp}, {"compName", title(ref.comp)}, {"layerId", layerID(ref.layer)}});
            if (result["examples"].size() == 3) break;
        }
        return result;
    };
    if (focus) {
        if (!users[c.id].empty()) (*focus)["comp"]["usage"] = usage(c.id);
        for (auto& row : focus->at("layers")) {
            if (!row.contains("sourceItemId")) continue;
            auto key = row.at("sourceItemId").get<A_long>();
            if (users[key].size() > 1) row["sourceUsage"] = usage(key);
        }
        return {};
    }

    // Walk down to all sources. Walk back up from those sources to include
    // other branches affected by edits, without expanding unrelated siblings.
    std::vector<A_long> queue{c.id};
    std::set<A_long> seen{c.id};
    std::vector<size_t> order;
    std::set<size_t> emitted;
    for (bool upstream : {false, true}) {
        for (size_t i = 0; i < queue.size(); ++i) {
            for (auto index : (upstream ? users : inputs)[queue[i]]) {
                auto key = upstream ? links[index].comp : links[index].source;
                if (seen.insert(key).second) queue.push_back(key);
                if (emitted.insert(index).second) order.push_back(index);
            }
        }
    }
    const auto start = size_t(integer(args.at("offset"), 0, INT32_MAX));
    const auto limit = size_t(integer(args.at("limit"), 1, 200));
    Json rows = Json::array();
    for (size_t i = start; i < order.size() && rows.size() < limit; ++i) {
        const auto& link = links[order[i]];
        AEGP_ItemType type{};
        AEGP_ItemFlags flags{};
        auto source = nodes.at(link.source);
        AE(items->AEGP_GetItemType(source, &type));
        AE(items->AEGP_GetItemFlags(source, &flags));
        rows.push_back({{"compId", link.comp}, {"compName", title(link.comp)},
                        {"layerId", layerID(link.layer)}, {"sourceItemId", link.source},
                        {"sourceName", title(link.source)}, {"sourceType", type == AEGP_ItemType_COMP ? "comp" : "footage"},
                        {"sourceUses", users[link.source].size()}, {"missing", bool(flags & AEGP_ItemFlag_MISSING)},
                        {"missingProxy", bool(flags & AEGP_ItemFlag_MISSING_PROXY)}});
    }
    return {{"compId", c.id}, {"usage", usage(c.id)}, {"offset", start}, {"total", order.size()},
            {"links", std::move(rows)}, {"renderStamp", renderStamp()}};
}
} // namespace aemcp
