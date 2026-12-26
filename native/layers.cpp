#include "host.hpp"
#include <algorithm>
#include <cmath>
#include <set>
#include <utility>

namespace aemcp {
namespace {
const char* kind(AEGP_ObjectType t, AEGP_LayerFlags f) {
    if (f & AEGP_LayerFlag_NULL_LAYER) return "null";
    if (f & AEGP_LayerFlag_ADJUSTMENT_LAYER) return "adjustment";
    switch (t) {
    case AEGP_ObjectType_TEXT: return "text";
    case AEGP_ObjectType_VECTOR: return "shape";
    case AEGP_ObjectType_CAMERA: return "camera";
    case AEGP_ObjectType_LIGHT: return "light";
    default: return "av";
    }
}

class Property {
    Host& host;
    AEGP_StreamRefH ref{};
public:
    Property(Host& h, AEGP_LayerH layer, AEGP_LayerStream type) : host(h) {
        AE(host.streams->AEGP_GetNewLayerStream(host.id, layer, type, &ref));
    }
    Property(Property& leader, A_short dimension) : host(leader.host) {
        AE(host.dynamic->AEGP_GetSeparationFollower(leader.ref, dimension, &ref));
    }
    Property(const Property&) = delete;
    ~Property() { host.streams->AEGP_DisposeStream(ref); }

    int count() {
        A_long keys{};
        AE(host.keys->AEGP_GetStreamNumKFs(ref, &keys));
        return keys;
    }
    A_Time keyTime(A_long index) {
        A_Time time{};
        AE(host.keys->AEGP_GetKeyframeTime(ref, index, AEGP_LTimeMode_CompTime, &time));
        return time;
    }
    bool expression() {
        A_Boolean enabled{};
        AE(host.streams->AEGP_GetExpressionState(host.id, ref, &enabled));
        return enabled;
    }
    void animation(const char* key, Json& layer) {
        const auto n = count();
        const auto expr = expression();
        if (n <= 0 && !expr) return;
        auto& info = layer["animation"][key];
        if (expr) info["expression"] = true;
        if (n > 0) {
            info["keys"] = n;
            info["start"] = seconds(keyTime(0));
            info["end"] = seconds(keyTime(n - 1));
        }
    }
    void requireWritable(bool keyframes) {
        if (expression()) throw std::runtime_error("This property is controlled by an expression.");
        if (!keyframes && count() > 0)
            throw std::runtime_error("Cannot replace an animated property with a static value.");
    }
    bool separatedPosition() {
        A_Boolean leader{}, separated{};
        AE(host.dynamic->AEGP_IsSeparationLeader(ref, &leader));
        if (leader) AE(host.dynamic->AEGP_AreDimensionsSeparated(ref, &separated));
        return separated != 0;
    }
    void describePosition(Json& row) {
        if (!separatedPosition()) return animation("position", row);
        row["positionSeparated"] = true;
        A_short dimensions{};
        AE(host.keys->AEGP_GetStreamValueDimensionality(ref, &dimensions));
        if (dimensions != 2 && dimensions != 3) throw std::runtime_error("Unexpected position dimensionality.");
        const char* axes[] = {"positionX", "positionY", "positionZ"};
        for (A_short i = 0; i < dimensions; ++i) Property(*this, i).animation(axes[i], row);
    }
    void requirePosition() {
        if (separatedPosition()) throw std::runtime_error("Cannot edit separated position dimensions.");
        requireWritable(false);
    }
    void setXY(A_Time time, double x, double y) {
        sample(time, [&](AEGP_StreamValue2& v) {
            v.val.two_d.x = x;
            v.val.two_d.y = y;
            AE(host.streams->AEGP_SetStreamValue(host.id, ref, &v));
        });
    }
    template<class F> void sample(A_Time time, F use) {
        AEGP_StreamValue2 value{};
        AE(host.streams->AEGP_GetNewStreamValue(host.id, ref, AEGP_LTimeMode_CompTime, &time, false, &value));
        Cleanup dispose{[&] { host.streams->AEGP_DisposeStreamValue(&value); }};
        use(value);
    }
    std::string content(A_Time time) {
        std::string result;
        sample(time, [&](AEGP_StreamValue2& value) {
            AEGP_MemHandle data{};
            AE(host.text->AEGP_GetNewText(host.id, value.val.text_documentH, &data));
            result = host.read(data);
        });
        return result;
    }
    void setContent(A_Time time, const Text& text) {
        sample(time, [&](AEGP_StreamValue2& value) {
            AE(host.text->AEGP_SetText(value.val.text_documentH, text.data(), static_cast<A_long>(text.size() - 1)));
            AE(host.streams->AEGP_SetStreamValue(host.id, ref, &value));
        });
    }
    void describeOpacity(A_Time time, Json& row) {
        sample(time, [&](AEGP_StreamValue2& v) { row["opacity"] = v.val.one_d; });
        row["opacityKeys"] = count();
        if (expression()) row["opacityExpression"] = true;
    }
    void setOpacity(double opacity, A_Time* time = nullptr) {
        AEGP_StreamValue2 v{};
        v.streamH = ref;
        v.val.one_d = opacity;
        if (!time) {
            AE(host.streams->AEGP_SetStreamValue(host.id, ref, &v));
            return;
        }
        AEGP_KeyframeIndex index{};
        AE(host.keys->AEGP_InsertKeyframe(ref, AEGP_LTimeMode_CompTime, time, &index));
        AE(host.keys->AEGP_SetKeyframeValue(ref, index, &v));
    }
};

void fitText(Host& host, const Comp& c, AEGP_LayerH h) {
    A_FloatRect bounds{};
    AE(host.layer->AEGP_GetLayerMaskedBounds(h, AEGP_LTimeMode_CompTime, &c.now, &bounds));
    const auto w = bounds.right - bounds.left;
    const auto height = bounds.bottom - bounds.top;
    if (w <= 0 || height <= 0) throw std::runtime_error("AE returned empty text bounds.");
    // Point text inherits the last font and point size used in this AE install.
    // Size by visible glyph bounds so the same title occupies the same space.
    const auto body = Property(host, h, AEGP_LayerStream_SOURCE_TEXT).content(c.now);
    const double lines = 1.0 + std::count(body.begin(), body.end(), '\r');
    const auto scale = std::min({10000.0, 90.0 * c.width / w,
                                 std::min(90.0, lines * 16.0) * c.height / height});
    Property(host, h, AEGP_LayerStream_ANCHORPOINT).setXY(c.now, bounds.left + w/2, bounds.top + height/2);
    Property(host, h, AEGP_LayerStream_SCALE).setXY(c.now, scale, scale);
}

void validatePosition(const Json& p) {
    number(p.at("x"), -1000000, 1000000);
    number(p.at("y"), -1000000, 1000000);
}

void position(Host& host, const Comp& c, AEGP_LayerH h, const Json& p) {
    Property(host, h, AEGP_LayerStream_POSITION).setXY(c.now, p.at("x").get<double>(), p.at("y").get<double>());
}

Text sourceText(const Json& raw) {
    auto str = raw.get<std::string>();
    std::string normalized;
    for (size_t i = 0; i < str.size(); ++i) {
        if (str[i] == '\n' && i > 0 && str[i - 1] == '\r') continue;
        normalized.push_back(str[i] == '\n' ? '\r' : str[i]);
    }
    return utf16(normalized);
}

AEGP_LayerH selectedLayer(const AEGP_CollectionItemV2& i) {
    switch (i.type) {
    case AEGP_CollectionItemType_LAYER: return i.u.layer.layerH;
    case AEGP_CollectionItemType_MASK: return i.u.mask.layerH;
    case AEGP_CollectionItemType_EFFECT: return i.u.effect.layerH;
    case AEGP_CollectionItemType_MASK_VERTEX: return i.u.mask_vertex.mask_sel.layerH;
    case AEGP_CollectionItemType_STREAM:
    case AEGP_CollectionItemType_KEYFRAME: {
        const auto& s = i.type == AEGP_CollectionItemType_STREAM ? i.u.stream : i.u.keyframe.stream_coll;
        if (s.type == AEGP_StreamCollectionItemType_LAYER) return s.u.layer_stream.layerH;
        if (s.type == AEGP_StreamCollectionItemType_MASK) return s.u.mask_stream.mask.layerH;
        if (s.type == AEGP_StreamCollectionItemType_EFFECT) return s.u.effect_stream.effect.layerH;
        break;
    }
    }
    return nullptr;
}
} // namespace

A_long Host::layerID(AEGP_LayerH handle) {
    AEGP_LayerIDVal value{};
    AE(layer->AEGP_GetLayerID(handle, &value));
    return value;
}

// Layer boundaries are temporal evidence, never a claim that a particular
// layer caused a pixel change. Read key times, not expression-driven values.
Json Host::motionCues(const Comp& c, const Json& args) {
    const auto stamp = renderStamp();
    const auto first = integer(args.at("firstFrame"), 0, INT32_MAX);
    const auto last = integer(args.at("lastFrame"), first, INT32_MAX);
    if (last - first < 2 || last - first >= 96) throw std::runtime_error("Choose 3 to 96 consecutive frames.");
    sampleTime(c, {{"frame", last}}); // Reject invalid ranges before the first render.
    const auto step = seconds(c.frameDuration);
    const auto wanted = args.contains("layerId") ? integer(args.at("layerId"), 1, INT32_MAX) : 0;
    Json cues = Json::array();
    int keysLeft = 8192;
    bool limited = !wanted && c.count > 1024;
    const A_long count = wanted ? 1 : std::min<A_long>(c.count, 1024);
    for (A_long i = 0; i < count; ++i) {
        if (cues.size() >= 2048) { limited = true; break; }
        AEGP_LayerH h{};
        if (wanted) {
            AE(layer->AEGP_GetLayerFromLayerID(c.handle, wanted, &h));
            if (!h || layerID(h) != wanted) throw std::runtime_error("Layer not found in this composition.");
        } else {
            AE(layer->AEGP_GetCompLayerByIndex(c.handle, i, &h));
        }
        AEGP_LayerFlags flags{};
        AE(layer->AEGP_GetLayerFlags(h, &flags));
        if (!(flags & AEGP_LayerFlag_VIDEO_ACTIVE) || (flags & AEGP_LayerFlag_NULL_LAYER)) continue;
        A_Time start{}, duration{};
        AE(layer->AEGP_GetLayerInPoint(h, AEGP_LTimeMode_CompTime, &start));
        AE(layer->AEGP_GetLayerDuration(h, AEGP_LTimeMode_CompTime, &duration));
        const auto begin = seconds(start), end = begin + seconds(duration);
        if (end < (first - 1) * step || begin > last * step + 1e-9) continue;
        const auto lid = layerID(h);
        auto add = [&](double t, const char* kind) {
            // The first sample at or after a subframe event. The out point
            // belongs to the first excluded frame, not the last visible one.
            const auto frame = std::ceil((t - 1e-9) / step);
            if (frame < first || frame > last) return;
            if (cues.size() >= 2048) { limited = true; return; }
            cues.push_back({{"frameIndex", static_cast<int>(frame)}, {"time", t},
                            {"layerId", lid}, {"kind", kind}});
        };
        add(begin, "in");
        add(end, "out");
        A_Boolean legal{};
        AE(streams->AEGP_IsStreamLegal(h, AEGP_LayerStream_OPACITY, &legal));
        if (!legal) continue;
        Property opacity(*this, h, AEGP_LayerStream_OPACITY);
        const auto n = opacity.count();
        for (int k = 0; k < n; ++k) {
            if (!keysLeft || cues.size() >= 2048) { limited = true; break; }
            --keysLeft;
            add(seconds(opacity.keyTime(k)), "opacityKey");
        }
    }
    if (stamp != renderStamp()) throw std::runtime_error("Project changed during motion inspection.");
    return {{"compId", c.id}, {"layerId", wanted}, {"frameDuration", timeJSON(c.frameDuration)},
            {"renderStamp", stamp}, {"cues", std::move(cues)}, {"limited", limited}};
}

Json Host::layers(const Comp& c, const Json& args, bool focus, bool track) {
    // Keep comp.time at the actual playhead. Read every stream and its
    // transform at the same sample as the rendered frame, without seeking.
    const auto at = focus && args.contains("time") ? sampleTime(c, args) : c.now;
    const int start = focus ? 0 : integer(args.at("offset"), 0, INT32_MAX);
    const int limit = integer(args.at("limit"), 1, focus ? 32 : 200);
    AEGP_Collection2H selected{};
    AE(comps->AEGP_GetNewCollectionFromCompSelection(id, c.handle, &selected));
    Cleanup release{[&] { selection->AEGP_DisposeCollection(selected); }};
    A_u_long count{};
    AE(selection->AEGP_GetCollectionNumItems(selected, &count));
    std::set<A_long> selectedIds;
    for (A_u_long n = 0; n < count; ++n) {
        AEGP_CollectionItemV2 entry{};
        AE(selection->AEGP_GetCollectionItemByIndex(selected, n, &entry));
        if (auto target = selectedLayer(entry)) selectedIds.insert(layerID(target));
    }

    // Resolve explicit and selected IDs directly, even on a timeline with thousands of layers.
    std::vector<A_long> indexes;
    std::set<A_long> requested;
    Json missing = Json::array();
    if (focus) {
        auto include = [&](A_long wanted) {
            if (!requested.insert(wanted).second) return;
            AEGP_LayerH handle{};
            if (layer->AEGP_GetLayerFromLayerID(c.handle, wanted, &handle) || !handle || layerID(handle) != wanted) {
                missing.push_back(wanted);
                return;
            }
            A_long index{};
            AE(layer->AEGP_GetLayerIndex(handle, &index));
            indexes.push_back(index);
        };
        if (args.contains("layerIds")) {
            const auto& ids = args.at("layerIds");
            if (!ids.is_array() || ids.size() > size_t(limit))
                throw std::runtime_error("Specify no more layerIds than the context limit.");
            for (const auto& value : ids) include(integer(value, 1, INT32_MAX));
        }
        // A small composition fits in the requested view. Keep layout neighbours
        // available even when AE left a single layer selected after a script.
        if (!requested.empty() || c.count > limit) {
            for (auto lid : selectedIds) {
                if (indexes.size() == size_t(limit)) break;
                include(lid);
            }
        }
    }
    if (requested.empty()) {
        for (A_long i = start; i < c.count && indexes.size() < size_t(limit); ++i) indexes.push_back(i);
    }
    Json rows = Json::array();
    for (auto i : indexes) {
        AEGP_LayerH h{}, parent{};
        AE(layer->AEGP_GetCompLayerByIndex(c.handle, i, &h));
        auto lid = layerID(h);
        if (!requested.empty() && !requested.count(lid))
            throw std::runtime_error("The selected layer changed. Read its context again.");
        AEGP_ObjectType type{};
        AEGP_LayerFlags flags{};
        A_Time in{}, duration{};
        AE(layer->AEGP_GetLayerObjectType(h, &type));
        AE(layer->AEGP_GetLayerFlags(h, &flags));
        AE(layer->AEGP_GetLayerInPoint(h, AEGP_LTimeMode_CompTime, &in));
        AE(layer->AEGP_GetLayerDuration(h, AEGP_LTimeMode_CompTime, &duration));
        AE(layer->AEGP_GetLayerParent(h, &parent));
        AEGP_MemHandle name{}, source{};
        AE(layer->AEGP_GetLayerName(id, h, &name, &source));
        auto title = read(name);
        auto sourceName = read(source);
        Json row = {{"id", lid}, {"index", i + 1}, {"type", kind(type, flags)},
                    {"name", title.empty() ? sourceName : title},
                    {"locked", bool(flags & AEGP_LayerFlag_LOCKED)},
                    {"visible", bool(flags & AEGP_LayerFlag_VIDEO_ACTIVE)},
                    {"is3D", bool(flags & AEGP_LayerFlag_LAYER_IS_3D)},
                    {"in", seconds(in)}, {"out", seconds(in) + seconds(duration)}};
        if (parent) row["parentId"] = layerID(parent);
        if ((focus || track) && (flags & AEGP_LayerFlag_SOLO)) row["solo"] = true;
        if ((focus || track) && type != AEGP_ObjectType_CAMERA && type != AEGP_ObjectType_LIGHT) {
            A_long effectCount{};
            AE(effects->AEGP_GetLayerNumEffects(h, &effectCount));
            if (effectCount) row["effectCount"] = effectCount;
        }
        if ((focus || track) && type == AEGP_ObjectType_AV) {
            AEGP_ItemH sourceItem{};
            AE(layer->AEGP_GetLayerSourceItem(h, &sourceItem));
            if (sourceItem) {
                AEGP_ItemType sourceType{};
                A_long itemId{};
                AE(items->AEGP_GetItemType(sourceItem, &sourceType));
                AE(items->AEGP_GetItemID(sourceItem, &itemId));
                row["sourceItemId"] = itemId;
                if (sourceType == AEGP_ItemType_COMP) row["type"] = "precomp";
            }
        }
        if (type == AEGP_ObjectType_TEXT || (focus && type == AEGP_ObjectType_VECTOR)) {
            A_FloatRect bounds{};
            AE(layer->AEGP_GetLayerMaskedBounds(h, AEGP_LTimeMode_CompTime, &at, &bounds));
            row[focus ? "sourceBounds" : "textBounds"] = {bounds.left, bounds.top, bounds.right, bounds.bottom};
            if (focus) {
                A_Boolean planar{};
                AE(layer->AEGP_IsLayer2D(h, &planar));
                if (planar) {
                    // Enclose the transformed local rectangle in comp pixels. Do
                    // not project 3D geometry through an assumed camera.
                    A_Matrix4 transform{};
                    AE(layer->AEGP_GetLayerToWorldXform(h, &at, &transform));
                    auto extent = [&](int axis) {
                        auto x = transform.mat[0][axis], y = transform.mat[1][axis], t = transform.mat[3][axis];
                        auto x0 = x * bounds.left, x1 = x * bounds.right;
                        auto y0 = y * bounds.top, y1 = y * bounds.bottom;
                        return std::make_pair(t + std::min(x0, x1) + std::min(y0, y1),
                                              t + std::max(x0, x1) + std::max(y0, y1));
                    };
                    auto [left, right] = extent(0);
                    auto [top, bottom] = extent(1);
                    row["compBounds"] = {left, top, right, bottom};
                }
            }
        }
        if (type == AEGP_ObjectType_TEXT) {
            Property textProp(*this, h, AEGP_LayerStream_SOURCE_TEXT);
            auto content = textProp.content(at);
            if (focus && content.size() > 512) {
                size_t end = 512;
                while ((static_cast<unsigned char>(content[end]) & 0xc0) == 0x80) --end;
                content.resize(end);
                row["textTruncated"] = true;
            }
            row["text"] = std::move(content);
            if (focus) textProp.animation("text", row);
            else {
                row["textKeys"] = textProp.count();
                if (textProp.expression()) row["textExpression"] = true;
            }
        }
        A_Boolean legal{};
        AE(streams->AEGP_IsStreamLegal(h, AEGP_LayerStream_OPACITY, &legal));
        if (legal) {
            Property opacity(*this, h, AEGP_LayerStream_OPACITY);
            if (focus) {
                opacity.sample(at, [&](AEGP_StreamValue2& v) { row["opacity"] = v.val.one_d; });
                opacity.animation("opacity", row);
            } else opacity.describeOpacity(at, row);
        }
        AE(streams->AEGP_IsStreamLegal(h, AEGP_LayerStream_POSITION, &legal));
        if (legal) {
            AEGP_StreamVal2 v{};
            AEGP_StreamType t{};
            AE(streams->AEGP_GetLayerStreamValue(h, AEGP_LayerStream_POSITION, AEGP_LTimeMode_CompTime,
                                                  &at, false, &v, &t));
            row["position"] = {v.two_d.x, v.two_d.y};
            if (flags & AEGP_LayerFlag_LAYER_IS_3D) row["position"].push_back(v.three_d.z);
            if (focus) Property(*this, h, AEGP_LayerStream_POSITION).describePosition(row);
        }
        if (type == AEGP_ObjectType_TEXT || focus || track) {
            for (auto stream : {AEGP_LayerStream_ANCHORPOINT, AEGP_LayerStream_SCALE}) {
                AE(streams->AEGP_IsStreamLegal(h, stream, &legal));
                if (!legal) continue;
                AEGP_StreamVal2 v{};
                AE(streams->AEGP_GetLayerStreamValue(h, stream, AEGP_LTimeMode_CompTime,
                                                      &at, false, &v, nullptr));
                auto key = stream == AEGP_LayerStream_SCALE ? "scale" : "anchorPoint";
                auto& pair = row[key];
                pair = {v.two_d.x, v.two_d.y};
                if (flags & AEGP_LayerFlag_LAYER_IS_3D) pair.push_back(v.three_d.z);
                if (focus) Property(*this, h, stream).animation(key, row);
            }
        }
        if (focus || track) {
            AE(streams->AEGP_IsStreamLegal(h, AEGP_LayerStream_ROTATION, &legal));
            if (legal) {
                Property rotation(*this, h, AEGP_LayerStream_ROTATION);
                rotation.sample(at, [&](AEGP_StreamValue2& v) { row["rotationZ"] = v.val.one_d; });
                rotation.animation("rotationZ", row);
            }
        }
        rows.push_back(std::move(row));
    }
    Json result = {{"comp", describe(c)}, {"selectedLayerIds", selectedIds}, {"layers", std::move(rows)}};
    if (focus) {
        if (args.value("includeUsage", false)) dependencies(c, args, &result);
        result["sampleTime"] = seconds(at);
        result["missingLayerIds"] = std::move(missing);
        result["renderStamp"] = renderStamp();
    }
    return result;
}

Json Host::addText(const Comp& c, const Json& args) {
    auto body = sourceText(args.at("text"));
    if (std::all_of(body.begin(), body.end(), [](auto ch) { return ch <= ' '; }))
        throw std::runtime_error("Specify visible text for the new layer.");
    if (args.contains("position")) validatePosition(args.at("position"));
    return change("AE MCP: Add text", [&] {
        AEGP_LayerH created{};
        AE(comps->AEGP_CreateTextLayerInComp(c.handle, true, &created));
        Property(*this, created, AEGP_LayerStream_SOURCE_TEXT).setContent(c.now, body);
        fitText(*this, c, created);
        if (args.contains("position")) position(*this, c, created, args.at("position"));
        return Json{{"layerId", layerID(created)}, {"compId", c.id}};
    });
}

std::vector<AEGP_LayerH> Host::preflight(const Comp& c, const Json& changes, Json& progress) {
    if (!changes.is_array() || changes.empty() || changes.size() > 200)
        throw std::runtime_error("Provide 1–200 layer changes.");
    std::vector<AEGP_LayerH> targets;
    std::set<int> ids;
    for (const auto& edit : changes) {
        progress["index"] = targets.size();
        int lid = integer(edit.at("layerId"), 1, INT32_MAX);
        if (!ids.insert(lid).second) throw std::runtime_error("Duplicate layer ID in one edit.");
        AEGP_LayerH h{};
        if (layer->AEGP_GetLayerFromLayerID(c.handle, lid, &h) || !h || layerID(h) != lid)
            throw std::runtime_error("Layer " + std::to_string(lid) + " not found. Read ae_layers.");
        AEGP_LayerFlags flags{};
        AE(layer->AEGP_GetLayerFlags(h, &flags));
        if (flags & AEGP_LayerFlag_LOCKED)
            throw std::runtime_error("Layer " + std::to_string(lid) + " is locked.");
        if (edit.size() <= 1) throw std::runtime_error("Specify a property to edit.");
        if (edit.contains("text") || edit.value("fitText", false)) {
            AEGP_ObjectType type{};
            AE(layer->AEGP_GetLayerObjectType(h, &type));
            if (type != AEGP_ObjectType_TEXT) throw std::runtime_error("Not a text layer.");
            if (edit.contains("text")) sourceText(edit.at("text"));
            Property(*this, h, AEGP_LayerStream_SOURCE_TEXT).requireWritable(false);
        }
        if (edit.contains("position") || edit.value("fitText", false)) {
            if (flags & AEGP_LayerFlag_LAYER_IS_3D) throw std::runtime_error("Choose a 2D layer.");
            if (edit.contains("position")) {
                validatePosition(edit.at("position"));
                Property(*this, h, AEGP_LayerStream_POSITION).requirePosition();
            }
            if (edit.value("fitText", false)) {
                Property(*this, h, AEGP_LayerStream_ANCHORPOINT).requireWritable(false);
                Property(*this, h, AEGP_LayerStream_SCALE).requireWritable(false);
            }
        }
        if (edit.contains("name")) {
            auto name = utf16(edit.at("name").get<std::string>());
            if (name.size() < 2 || name.size() > 256) throw std::runtime_error("Invalid layer name.");
        }
        if (edit.contains("visible")) edit.at("visible").get<bool>();
        const bool animate = edit.contains("opacityKeys");
        if (edit.contains("opacity") || animate) {
            if (animate && edit.contains("opacity"))
                throw std::runtime_error("Choose opacity or opacityKeys, not both.");
            Property(*this, h, AEGP_LayerStream_OPACITY).requireWritable(animate);
            if (animate) {
                const auto& keysIn = edit.at("opacityKeys");
                if (!keysIn.is_array() || keysIn.empty()) throw std::runtime_error("Missing opacity keys.");
                double last = -1;
                for (const auto& key : keysIn) {
                    auto t = compTime(c, number(key.at("time"), 0, seconds(c.duration)));
                    if (seconds(t) <= last) throw std::runtime_error("Key times must be strictly increasing.");
                    last = seconds(t);
                    number(key.at("value"), 0, 100);
                }
            } else number(edit.at("opacity"), 0, 100);
        }
        targets.push_back(h);
    }
    progress.erase("index");
    return targets;
}

Json Host::edit(const Comp& c, const Json& args, Json& progress) {
    const auto& changes = args.at("changes");
    const auto targets = preflight(c, changes, progress);
    return change("AE MCP: Edit layers", [&] {
        std::set<int> ids;
        for (size_t i = 0; i < changes.size(); ++i) {
            progress["index"] = i;
            auto h = targets[i];
            const auto& edit = changes[i];
            ids.insert(edit.at("layerId").get<int>());
            progress["writing"] = true;
            if (edit.contains("text"))
                Property(*this, h, AEGP_LayerStream_SOURCE_TEXT).setContent(c.now, sourceText(edit.at("text")));
            if (edit.value("fitText", false)) fitText(*this, c, h);
            if (edit.contains("position")) position(*this, c, h, edit.at("position"));
            if (edit.contains("name")) {
                auto name = utf16(edit.at("name").get<std::string>());
                AE(layer->AEGP_SetLayerName(h, name.data()));
            }
            if (edit.contains("visible"))
                AE(layer->AEGP_SetLayerFlag(h, AEGP_LayerFlag_VIDEO_ACTIVE, edit.at("visible").get<bool>()));
            if (edit.contains("opacity"))
                Property(*this, h, AEGP_LayerStream_OPACITY).setOpacity(edit.at("opacity").get<double>());
            if (edit.contains("opacityKeys")) {
                Property prop(*this, h, AEGP_LayerStream_OPACITY);
                for (const auto& key : edit.at("opacityKeys")) {
                    auto t = compTime(c, key.at("time").get<double>());
                    prop.setOpacity(key.at("value").get<double>(), &t);
                }
            }
            progress["completed"] = i + 1;
            progress.erase("index");
        }
        return Json{{"compId", c.id}, {"editedLayerIds", ids}};
    });
}
} // namespace aemcp
