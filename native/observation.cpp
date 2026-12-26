#include "host.hpp"
#include <algorithm>
#include <cmath>
#include <map>
#include <set>

namespace aemcp {
namespace {
const char* interpolation(AEGP_KeyframeInterpolationType t) {
    switch (t) {
    case AEGP_KeyInterp_NONE: return "none";
    case AEGP_KeyInterp_LINEAR: return "linear";
    case AEGP_KeyInterp_BEZIER: return "bezier";
    case AEGP_KeyInterp_HOLD: return "hold";
    default: throw std::runtime_error("Unsupported keyframe interpolation.");
    }
}

const char* typeName(AEGP_StreamType t) {
    switch (t) {
    case AEGP_StreamType_OneD: return "number";
    case AEGP_StreamType_TwoD: return "vector2";
    case AEGP_StreamType_ThreeD: return "vector3";
    case AEGP_StreamType_TwoD_SPATIAL: return "point2";
    case AEGP_StreamType_ThreeD_SPATIAL: return "point3";
    case AEGP_StreamType_COLOR: return "color";
    case AEGP_StreamType_TEXT_DOCUMENT: return "text";
    case AEGP_StreamType_LAYER_ID: return "layerId";
    case AEGP_StreamType_MASK_ID: return "maskId";
    default: throw std::runtime_error("Unsupported property type.");
    }
}

Json value(Host& h, AEGP_StreamType type, const AEGP_StreamVal2& v) {
    switch (type) {
    case AEGP_StreamType_OneD: return v.one_d;
    case AEGP_StreamType_TwoD:
    case AEGP_StreamType_TwoD_SPATIAL: return {v.two_d.x, v.two_d.y};
    case AEGP_StreamType_ThreeD:
    case AEGP_StreamType_ThreeD_SPATIAL: return {v.three_d.x, v.three_d.y, v.three_d.z};
    case AEGP_StreamType_COLOR: return {v.color.redF, v.color.greenF, v.color.blueF, v.color.alphaF};
    case AEGP_StreamType_LAYER_ID: return v.layer_id;
    case AEGP_StreamType_MASK_ID: return v.mask_id;
    case AEGP_StreamType_TEXT_DOCUMENT: {
        AEGP_MemHandle data{};
        AE(h.text->AEGP_GetNewText(h.id, v.text_documentH, &data));
        return h.read(data);
    }
    default: throw std::runtime_error("Unsupported value.");
    }
}

Json keyframe(Host& h, AEGP_StreamRefH stream, AEGP_StreamType type, A_long index) {
    A_Time time{};
    AEGP_StreamValue2 v{};
    AE(h.keys->AEGP_GetKeyframeTime(stream, index, AEGP_LTimeMode_CompTime, &time));
    AE(h.keys->AEGP_GetNewKeyframeValue(h.id, stream, index, &v));
    Cleanup release{[&] { h.streams->AEGP_DisposeStreamValue(&v); }};
    AEGP_KeyframeInterpolationType in{}, out{};
    AEGP_KeyframeFlags flags{};
    AE(h.keys->AEGP_GetKeyframeInterpolation(stream, index, &in, &out));
    AE(h.keys->AEGP_GetKeyframeFlags(stream, index, &flags));
    Json k = {{"time", seconds(time)}, {"value", value(h, type, v.val)}, {"flags", flags},
              {"inInterpolation", interpolation(in)}, {"outInterpolation", interpolation(out)}};
    if (type != AEGP_StreamType_TEXT_DOCUMENT && type != AEGP_StreamType_LAYER_ID && type != AEGP_StreamType_MASK_ID) {
        A_short n{};
        AE(h.keys->AEGP_GetStreamTemporalDimensionality(stream, &n));
        for (A_long i = 0; i < n; ++i) {
            AEGP_KeyframeEase a{}, b{};
            AE(h.keys->AEGP_GetKeyframeTemporalEase(stream, index, i, &a, &b));
            k["inEase"].push_back(Json{{"speed", a.speedF}, {"influence", a.influenceF}});
            k["outEase"].push_back(Json{{"speed", b.speedF}, {"influence", b.influenceF}});
        }
    }
    if (type == AEGP_StreamType_TwoD_SPATIAL || type == AEGP_StreamType_ThreeD_SPATIAL) {
        AEGP_StreamValue2 a{}, b{};
        AE(h.keys->AEGP_GetNewKeyframeSpatialTangents(h.id, stream, index, &a, &b));
        Cleanup tangents{[&] { h.streams->AEGP_DisposeStreamValue(&a); h.streams->AEGP_DisposeStreamValue(&b); }};
        k["inTangent"] = value(h, type, a.val);
        k["outTangent"] = value(h, type, b.val);
    }
    return k;
}

void describeStream(Host& h, AEGP_StreamRefH stream, A_Time at, bool keysOnly, bool expressions, Json& row) {
    AEGP_StreamType type{};
    AE(h.streams->AEGP_GetStreamType(stream, &type));
    row["type"] = typeName(type);
    A_char match[AEGP_MAX_STREAM_MATCH_NAME_SIZE]{};
    A_char units[AEGP_MAX_STREAM_UNITS_SIZE]{};
    AE(h.dynamic->AEGP_GetMatchName(stream, match));
    row["matchName"] = match;
    AE(h.streams->AEGP_GetStreamUnitsText(stream, true, units));
    row["unit"] = effectLabel(units);
    A_Boolean animatable{};
    AE(h.streams->AEGP_CanVaryOverTime(stream, &animatable));
    if (!keysOnly) {
        A_Boolean enabled{};
        if (animatable) AE(h.streams->AEGP_GetExpressionState(h.id, stream, &enabled));
        row["expressionEnabled"] = bool(enabled);
        if (expressions && animatable) {
            AEGP_MemHandle body{};
            AE(h.streams->AEGP_GetExpression(h.id, stream, &body));
            row["expression"] = h.read(body);
        }
        AEGP_StreamValue2 v{};
        const auto err = h.streams->AEGP_GetNewStreamValue(h.id, stream, AEGP_LTimeMode_CompTime, &at, false, &v);
        if (err) {
            A_char msg[1024]{};
            A_Err code{};
            h.utility->AEGP_GetLastErrorMessage(sizeof(msg), msg, &code);
            if (enabled) row["expressionError"] = (code == err && msg[0]) ? effectLabel(msg) : "Expression evaluation failed.";
            check(err, "AEGP_GetNewStreamValue");
        }
        Cleanup release{[&] { h.streams->AEGP_DisposeStreamValue(&v); }};
        row["value"] = value(h, type, v.val);
        // StreamSuite5 exposes evaluation errors, not JSX's property.expressionError.
        row["expressionError"] = nullptr;
        if (enabled || (expressions && row.contains("expression") && row.at("expression") != ""))
            row["expressionDiagnostics"] = "evaluationOnly";
    }
    A_long count{};
    if (animatable) AE(h.keys->AEGP_GetStreamNumKFs(stream, &count));
    row["keyCount"] = count;
    auto& keys = row["keys"] = Json::array();
    for (A_long i = 0; i < count; ++i) {
        if (i == 128) {
            row["truncated"] = "More than 128 keyframes.";
            break;
        }
        keys.push_back(keyframe(h, stream, type, i));
    }
}

void layerProperty(Host& h, AEGP_LayerH layer, std::string path, A_Time at, bool expressions, Json& row) {
    if (path == "name" || path == "visible") {
        row["matchName"] = path;
        row["unit"] = "";
        if (path == "name") {
            AEGP_MemHandle name{}, source{};
            AE(h.layer->AEGP_GetLayerName(h.id, layer, &name, &source));
            auto label = h.read(name), original = h.read(source);
            row["type"] = "string";
            row["value"] = label.empty() ? original : label;
        } else {
            AEGP_LayerFlags flags{};
            AE(h.layer->AEGP_GetLayerFlags(layer, &flags));
            row["type"] = "boolean";
            row["value"] = bool(flags & AEGP_LayerFlag_VIDEO_ACTIVE);
        }
        return;
    }
    const bool keysOnly = path.size() > 5 && path.compare(path.size()-5, 5, ".keys") == 0;
    if (keysOnly) path.resize(path.size()-5);
    static const std::map<std::string, AEGP_LayerStream> streams = {
        {"sourceText", AEGP_LayerStream_SOURCE_TEXT}, {"opacity", AEGP_LayerStream_OPACITY},
        {"anchorPoint", AEGP_LayerStream_ANCHORPOINT}, {"position", AEGP_LayerStream_POSITION},
        {"scale", AEGP_LayerStream_SCALE}, {"rotationZ", AEGP_LayerStream_ROTATION},
        {"rotationX", AEGP_LayerStream_ROTATE_X}, {"rotationY", AEGP_LayerStream_ROTATE_Y},
        {"orientation", AEGP_LayerStream_ORIENTATION}};
    int axis = -1;
    if (path == "positionX" || path == "positionY" || path == "positionZ") {
        axis = path.back() - 'X';
        path = "position";
    }
    const auto it = streams.find(path);
    if (it == streams.end()) throw std::runtime_error("Unsupported property path.");
    A_Boolean legal{};
    AE(h.streams->AEGP_IsStreamLegal(layer, it->second, &legal));
    if (!legal) throw std::runtime_error("Property unavailable on this layer.");
    AEGP_StreamRefH stream{}, follower{};
    AE(h.streams->AEGP_GetNewLayerStream(h.id, layer, it->second, &stream));
    Cleanup release{[&] {
        if (follower) h.streams->AEGP_DisposeStream(follower);
        h.streams->AEGP_DisposeStream(stream);
    }};
    if (path == "position") {
        A_Boolean leader{}, separated{};
        AE(h.dynamic->AEGP_IsSeparationLeader(stream, &leader));
        if (leader) AE(h.dynamic->AEGP_AreDimensionsSeparated(stream, &separated));
        if (separated && axis < 0) throw std::runtime_error("Choose positionX, positionY or positionZ.");
        if (axis >= 0) {
            A_short n{};
            AE(h.keys->AEGP_GetStreamValueDimensionality(stream, &n));
            if (!separated || axis >= n) throw std::runtime_error("Not a separated position axis.");
            AE(h.dynamic->AEGP_GetSeparationFollower(stream, static_cast<A_short>(axis), &follower));
        }
    }
    describeStream(h, follower ? follower : stream, at, keysOnly, expressions, row);
}

// Bind an indexed effect to its installed and parameter match names. The SDK
// has no stable per-instance ID for indistinguishable copies of the same effect.
void effectProperty(Host& h, AEGP_LayerH layer, const Json& spec, A_Time at, bool expressions, Json& row) {
    A_long count{};
    AE(h.effects->AEGP_GetLayerNumEffects(layer, &count));
    const int wanted = integer(spec.at("index"), 1, count);
    bool found = false;
    for (A_long i = 0; i < count; ++i) {
        AEGP_EffectRefH effect{};
        AE(h.effects->AEGP_GetLayerEffectByIndex(h.id, layer, i, &effect));
        Cleanup dispose{[&] { h.effects->AEGP_DisposeEffect(effect); }};
        AEGP_InstalledEffectKey key{};
        AE(h.effects->AEGP_GetInstalledKeyFromLayerEffect(effect, &key));
        A_char match[AEGP_MAX_EFFECT_MATCH_NAME_SIZE]{};
        AE(h.effects->AEGP_GetEffectMatchName(key, match));
        if (spec.at("matchName") != match) continue;
        if (i+1 != wanted) throw std::runtime_error("Effect moved or duplicate matchName is ambiguous.");
        A_long params{};
        AE(h.streams->AEGP_GetEffectNumParamStreams(effect, &params));
        auto param = integer(spec.at("parameterIndex"), 1, params-1);
        AEGP_StreamRefH stream{};
        AE(h.streams->AEGP_GetNewEffectStreamByIndex(h.id, effect, param, &stream));
        Cleanup release{[&] { h.streams->AEGP_DisposeStream(stream); }};
        describeStream(h, stream, at, false, expressions, row);
        if (row.at("matchName") != spec.at("parameterMatchName")) throw std::runtime_error("Effect parameter identity changed.");
        row["effect"] = spec;
        found = true;
    }
    if (!found) throw std::runtime_error("Effect identity changed.");
}
} // namespace

Json Host::snapshot(const Comp& c, const Json& scope, bool writing) {
    const auto& ids = scope.at("layerIds");
    auto paths = scope.value("properties", Json::array());
    auto fx = scope.value("effects", Json::array());
    if (!ids.is_array() || ids.empty() || ids.size() > 32 || !paths.is_array() || !fx.is_array() ||
        paths.size()+fx.size() == 0 || ids.size()*(paths.size()+fx.size()) > 128)
        throw std::runtime_error("Choose 1-32 layer IDs and 1-128 layer/property pairs.");
    bool expressions = scope.value("includeExpressions", false);
    auto at = sampleTime(c, scope);
    Json result = {{"project", address}, {"compId", c.id}, {"time", seconds(at)}, {"rows", Json::array()}};
    result["sampleTime"] = timeJSON(at);
    size_t remaining = 768 * 1024;
    std::set<int> seen;
    for (const auto& entry : ids) {
        const auto lid = integer(entry, 1, INT32_MAX);
        if (!seen.insert(lid).second) throw std::runtime_error("Duplicate observation layer.");
        AEGP_LayerH l{};
        const bool valid = !layer->AEGP_GetLayerFromLayerID(c.handle, lid, &l) && l && layerID(l) == lid;
        if (!valid && writing) throw std::runtime_error("Observed layer is missing. Refresh IDs.");
        auto readOne = [&](const std::string& path, const Json* effect) {
            Json row = {{"layerId", lid}, {"property", path}};
            try {
                if (!valid) throw std::runtime_error("Layer missing.");
                if (!remaining) throw std::runtime_error("Observation size limit reached.");
                if (effect) effectProperty(*this, l, *effect, at, expressions, row);
                else layerProperty(*this, l, path, at, expressions, row);
                const auto bytes = row.dump().size();
                if (bytes > remaining) {
                    row = {{"layerId", lid}, {"property", path}, {"truncated", "Observation exceeds 768 KiB."}};
                    remaining = 0;
                } else remaining -= bytes;
            } catch (const std::exception& e) {
                if (effect && writing) throw;
                const bool unsupported = std::string(e.what()).find("Unsupported ") == 0;
                row = {{"layerId", lid}, {"property", path}, {unsupported ? "unsupported" : "skipped", e.what()},
                       {"expressionError", row.value("expressionError", Json(nullptr))}};
            }
            result["rows"].push_back(std::move(row));
        };
        for (const auto& p : paths) readOne(p.get<std::string>(), nullptr);
        for (const auto& f : fx) {
            const auto path = "effects." + std::to_string(integer(f.at("index"), 1, INT32_MAX)) +
                              "." + std::to_string(integer(f.at("parameterIndex"), 1, INT32_MAX));
            readOne(path, &f);
        }
    }
    return result;
}
} // namespace aemcp
