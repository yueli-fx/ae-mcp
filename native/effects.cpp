#include "host.hpp"
#include <cmath>

namespace aemcp {
namespace {
Json installed(Host& host, AEGP_InstalledEffectKey key) {
    A_char match[AEGP_MAX_EFFECT_MATCH_NAME_SIZE]{};
    A_char name[AEGP_MAX_EFFECT_NAME_SIZE]{};
    A_char category[AEGP_MAX_EFFECT_CATEGORY_NAME_SIZE]{};
    AE(host.effects->AEGP_GetEffectMatchName(key, match));
    AE(host.effects->AEGP_GetEffectName(key, name));
    AE(host.effects->AEGP_GetEffectCategory(key, category));
    // Only the match name is defined as UTF-8 by the Effect Suite.
    return {{"matchName", match}, {"name", effectLabel(name)}, {"category", effectLabel(category)}};
}

std::string fold(std::string text) {
    for (auto& ch : text) if (ch >= 'A' && ch <= 'Z') ch += 'a' - 'A';
    return text;
}

Json parameter(Host& host, AEGP_EffectRefH effect, A_long index, A_Time at) {
    AEGP_StreamRefH stream{};
    AE(host.streams->AEGP_GetNewEffectStreamByIndex(host.id, effect, index, &stream));
    Cleanup dispose{[&] { host.streams->AEGP_DisposeStream(stream); }};
    AEGP_MemHandle name{};
    AE(host.streams->AEGP_GetStreamName(host.id, stream, false, &name));
    auto title = host.read(name);
    A_char match[AEGP_MAX_STREAM_MATCH_NAME_SIZE]{};
    AE(host.dynamic->AEGP_GetMatchName(stream, match));
    AEGP_StreamType type{};
    AE(host.streams->AEGP_GetStreamType(stream, &type));
    Json row = {{"index", index}, {"name", title}, {"matchName", match}};
    switch (type) {
    case AEGP_StreamType_OneD: {
        PF_ParamType control{};
        AE(host.effects->AEGP_GetEffectParamUnionByIndex(host.id, effect, index, &control, nullptr));
        row["type"] = control == PF_Param_CHECKBOX ? "checkbox" : control == PF_Param_POPUP ? "popup" :
                      control == PF_Param_ANGLE ? "angle" : "number";
        AEGP_StreamFlags flags{};
        A_FpLong lo{}, hi{};
        AE(host.streams->AEGP_GetStreamProperties(stream, &flags, &lo, &hi));
        if ((flags & AEGP_StreamFlag_HAS_MIN) && std::isfinite(lo)) row["min"] = lo;
        if ((flags & AEGP_StreamFlag_HAS_MAX) && std::isfinite(hi)) row["max"] = hi;
        break;
    }
    case AEGP_StreamType_TwoD:
    case AEGP_StreamType_TwoD_SPATIAL: row["type"] = "point"; break;
    case AEGP_StreamType_ThreeD:
    case AEGP_StreamType_ThreeD_SPATIAL: row["type"] = "point3D"; break;
    case AEGP_StreamType_COLOR: row["type"] = "color"; break;
    case AEGP_StreamType_LAYER_ID: row["type"] = "layerId"; break;
    case AEGP_StreamType_MASK_ID: row["type"] = "maskId"; break;
    case AEGP_StreamType_NO_DATA: row["type"] = "noData"; return row;
    default: row["type"] = "custom"; return row;
    }
    AEGP_StreamValue2 value{};
    AE(host.streams->AEGP_GetNewStreamValue(host.id, stream, AEGP_LTimeMode_CompTime, &at, false, &value));
    Cleanup release{[&] { host.streams->AEGP_DisposeStreamValue(&value); }};
    const auto& v = value.val;
    switch (type) {
    case AEGP_StreamType_OneD: row["value"] = v.one_d; break;
    case AEGP_StreamType_TwoD:
    case AEGP_StreamType_TwoD_SPATIAL: row["value"] = {v.two_d.x, v.two_d.y}; break;
    case AEGP_StreamType_ThreeD:
    case AEGP_StreamType_ThreeD_SPATIAL: row["value"] = {v.three_d.x, v.three_d.y, v.three_d.z}; break;
    case AEGP_StreamType_COLOR: row["value"] = {v.color.redF, v.color.greenF, v.color.blueF, v.color.alphaF}; break;
    case AEGP_StreamType_LAYER_ID: row["value"] = v.layer_id; break;
    case AEGP_StreamType_MASK_ID: row["value"] = v.mask_id; break;
    }
    // Layer, mask and static controls have values but no expression stream.
    A_Boolean animatable{};
    AE(host.streams->AEGP_CanVaryOverTime(stream, &animatable));
    row["canVaryOverTime"] = bool(animatable);
    if (!animatable) return row;
    A_long count{};
    AE(host.keys->AEGP_GetStreamNumKFs(stream, &count));
    if (count > 0) row["keys"] = count;
    A_Boolean expression{};
    AE(host.streams->AEGP_GetExpressionState(host.id, stream, &expression));
    if (expression) row["expression"] = true;
    return row;
}
} // namespace

Json Host::effectCatalog(const Json& args) {
    auto query = fold(args.value("search", ""));
    const int start = integer(args.at("offset"), 0, INT32_MAX);
    const int limit = integer(args.at("limit"), 1, 200);
    A_long count{};
    AE(effects->AEGP_GetNumInstalledEffects(&count));
    Json rows = Json::array();
    AEGP_InstalledEffectKey key = AEGP_InstalledEffectKey_NONE;
    int total = 0;
    for (A_long i = 0; i < count; ++i) {
        AE(effects->AEGP_GetNextInstalledEffect(key, &key));
        auto row = installed(*this, key);
        if (!query.empty()) {
            bool found = false;
            for (const auto& value : row)
                if (fold(value.get<std::string>()).find(query) != std::string::npos) found = true;
            if (!found) continue;
        }
        if (total++ >= start && rows.size() < size_t(limit)) rows.push_back(std::move(row));
    }
    return {{"installedCount", count}, {"offset", start}, {"total", total}, {"effects", std::move(rows)}};
}

Json Host::layerEffects(const Comp& c, const Json& args) {
    const auto target = integer(args.at("layerId"), 1, INT32_MAX);
    const int start = integer(args.at("offset"), 0, INT32_MAX);
    const int limit = integer(args.at("limit"), 1, 200);
    const auto time = sampleTime(c, args);
    AEGP_LayerH h{};
    AE(layer->AEGP_GetLayerFromLayerID(c.handle, target, &h));
    if (!h || layerID(h) != target) throw std::runtime_error("The requested layer is missing.");
    A_long count{};
    AE(effects->AEGP_GetLayerNumEffects(h, &count));
    const bool detail = args.contains("effectIndex");
    const auto first = detail ? integer(args.at("effectIndex"), 1, count) - 1 : start;
    Json rows = Json::array();
    for (A_long i = first; i < count && rows.size() < size_t(limit); ++i) {
        AEGP_EffectRefH effect{};
        AE(effects->AEGP_GetLayerEffectByIndex(id, h, i, &effect));
        Cleanup dispose{[&] { effects->AEGP_DisposeEffect(effect); }};
        AEGP_EffectFlags flags{};
        AE(effects->AEGP_GetEffectFlags(effect, &flags));
        Json row = {{"index", i+1}, {"enabled", bool(flags & AEGP_EffectFlags_ACTIVE)},
                    {"missing", bool(flags & AEGP_EffectFlags_MISSING)}};
        if (!(flags & AEGP_EffectFlags_MISSING)) {
            AEGP_InstalledEffectKey key{};
            AE(effects->AEGP_GetInstalledKeyFromLayerEffect(effect, &key));
            row.update(installed(*this, key));
            A_long params{};
            AE(streams->AEGP_GetEffectNumParamStreams(effect, &params));
            row["parameterCount"] = params > 0 ? params - 1 : 0;
            if (detail) {
                auto& list = row["parameters"] = Json::array();
                // Parameter zero is the effect's input image, not a JSX property.
                for (A_long j = 1; j < params && list.size() < size_t(limit); ++j)
                    if (j > start) list.push_back(parameter(*this, effect, j, time));
            }
        }
        rows.push_back(std::move(row));
        if (detail) break;
    }
    return {{"compId", c.id}, {"layerId", target}, {"sampleTime", seconds(time)}, {"effectCount", count},
            {"offset", start}, {"effects", std::move(rows)}, {"renderStamp", renderStamp()}};
}
} // namespace aemcp
