#include "host.hpp"
#include <cmath>

namespace aemcp {
namespace {
// AE renders continuously rasterized text and shapes into a cropped region of
// the comp. Ordinary AV receipts are in layer space, including masks/effects.
int sampleAlpha(Host& host, const Comp& comp, AEGP_LayerH h, A_Time at, double x, double y) {
    A_Time local{};
    AE(host.layer->AEGP_ConvertCompToLayerTime(h, &at, &local));
    // NewFromLayer freezes the ROI at the item's current time. SetTime alone
    // can clip a moving layer, even to an empty receipt. Create the options at
    // the requested time and restore the item before rendering or reporting errors.
    const auto* options = host.layerOptions.operator->();
    AEGP_LayerRenderOptionsH opts{};
    Cleanup dispose{[&] { if (opts) options->AEGP_Dispose(opts); }};
    const bool align = seconds(comp.now) != seconds(at);
    if (align) AE(host.items->AEGP_SetItemCurrentTime(comp.item, &at));
    const auto created = options->AEGP_NewFromLayer(host.id, h, &opts);
    if (align) AE(host.items->AEGP_SetItemCurrentTime(comp.item, &comp.now));
    check(created, "AEGP_NewFromLayer");
    AE(options->AEGP_SetTime(opts, local));
    AE(options->AEGP_SetDownsampleFactor(opts, 1, 1));
    AE(options->AEGP_SetWorldType(opts, AEGP_WorldType_8));
    AEGP_FrameReceiptH receipt{};
    AE(host.render->AEGP_RenderAndCheckoutLayerFrame(opts, nullptr, nullptr, &receipt));
    if (!receipt) throw std::runtime_error("AE did not return a layer render receipt.");
    Cleanup release{[&] { host.render->AEGP_CheckinFrame(receipt); }};
    AEGP_WorldH frame{};
    AE(host.render->AEGP_GetReceiptWorld(receipt, &frame));
    // A successful checkout of an empty or off-screen layer has no world.
    // Calling GetRenderedRegion on that receipt can terminate After Effects.
    if (!frame) return 0;
    A_LRect region{};
    AE(host.render->AEGP_GetRenderedRegion(receipt, &region));
    if (x < region.left || y < region.top || x >= region.right || y >= region.bottom) return 0;
    A_long width{}, height{};
    A_u_long stride{};
    PF_Pixel8* first{};
    AE(host.world->AEGP_GetSize(frame, &width, &height));
    AE(host.world->AEGP_GetRowBytes(frame, &stride));
    AE(host.world->AEGP_GetBaseAddr8(frame, &first));
    if (!first || width != region.right - region.left || height != region.bottom - region.top ||
        stride < size_t(width) * sizeof(PF_Pixel8)) throw std::runtime_error("Unexpected AE layer pixel region.");
    auto* row = reinterpret_cast<const PF_Pixel8*>(reinterpret_cast<const char*>(first) +
        size_t(y - region.top) * stride);
    return row[size_t(x - region.left)].alpha;
}
} // namespace

Json Host::pick(const Comp& c, const Json& args) {
    const auto stamp = renderStamp();
    const auto at = sampleTime(c, args);
    const int px = integer(args.at("x"), 0, c.width - 1);
    const int py = integer(args.at("y"), 0, c.height - 1);
    Json result = {{"status", "empty"}, {"compId", c.id}, {"time", seconds(at)},
                   {"x", px}, {"y", py}, {"renderStamp", stamp}};
    AEGP_CompFlags compFlags{};
    AE(comps->AEGP_GetCompFlags(c.handle, &compFlags));
    for (A_long i = 0; i < c.count; ++i) {
        AEGP_LayerH h{};
        AE(layer->AEGP_GetCompLayerByIndex(c.handle, i, &h));
        AEGP_LayerFlags flags{};
        AE(layer->AEGP_GetLayerFlags(h, &flags));
        if (flags & (AEGP_LayerFlag_NULL_LAYER | AEGP_LayerFlag_GUIDE_LAYER)) continue;
        AEGP_ObjectType type{};
        AE(layer->AEGP_GetLayerObjectType(h, &type));
        if (type == AEGP_ObjectType_CAMERA || type == AEGP_ObjectType_LIGHT) continue;
        A_Boolean enabled{}, active{};
        AE(layer->AEGP_IsLayerVideoReallyOn(h, &enabled));
        AE(layer->AEGP_IsVideoActive(h, AEGP_LTimeMode_CompTime, &at, &active));
        if (!enabled || !active) continue;
        AEGP_StreamVal2 opacity{};
        AE(streams->AEGP_GetLayerStreamValue(h, AEGP_LayerStream_OPACITY, AEGP_LTimeMode_CompTime,
                                              &at, false, &opacity, nullptr));
        if (opacity.one_d <= 0) continue;

        // An isolated alpha receipt cannot resolve inter-layer blending, a
        // separate track matte or depth. Do not pick through ambiguous layers.
        A_Boolean planar{}, matte{};
        AEGP_LayerTransferMode transfer{};
        AE(layer->AEGP_IsLayer2D(h, &planar));
        AE(layer->AEGP_DoesLayerHaveTrackMatte(h, &matte));
        AE(layer->AEGP_GetLayerTransferMode(h, &transfer));
        const char* reason = nullptr;
        if (!planar) reason = "3d";
        else if (matte) reason = "trackMatte";
        else if (flags & AEGP_LayerFlag_ADJUSTMENT_LAYER) reason = "adjustment";
        else if (type == AEGP_ObjectType_AV && flags & AEGP_LayerFlag_COLLAPSE) reason = "collapsed";
        else if ((flags & AEGP_LayerFlag_MOTION_BLUR) && (compFlags & AEGP_CompFlag_ENABLE_MOTION_BLUR)) reason = "motionBlur";
        else if (transfer.mode != PF_Xfer_IN_FRONT || transfer.flags & AEGP_TransferFlag_PRESERVE_ALPHA) reason = "blending";
        if (reason) {
            result["status"] = "unsupported";
            result["reason"] = reason;
            result["blockingLayerId"] = layerID(h);
            break;
        }
        double x = px + 0.5, y = py + 0.5;
        if (type == AEGP_ObjectType_AV) {
            A_Matrix4 m{};
            AE(layer->AEGP_GetLayerToWorldXform(h, &at, &m));
            const double a = m.mat[0][0], b = m.mat[0][1], u = m.mat[1][0], v = m.mat[1][1];
            const auto det = a*v - b*u;
            if (det == 0) continue;
            const double dx = x - m.mat[3][0], dy = y - m.mat[3][1];
            x = (v*dx - u*dy) / det;
            y = (a*dy - b*dx) / det;
            if (!std::isfinite(x) || !std::isfinite(y)) throw std::runtime_error("Invalid AE layer transform.");
        }
        auto alpha = sampleAlpha(*this, c, h, at, x, y);
        if (alpha * opacity.one_d < 50) continue; // rounds to zero in an 8-bit preview
        AEGP_MemHandle name{}, source{};
        AE(layer->AEGP_GetLayerName(id, h, &name, &source));
        auto title = read(name), original = read(source);
        result["status"] = "hit";
        result["layerId"] = layerID(h);
        result["index"] = i + 1;
        result["name"] = title.empty() ? original : title;
        result["locked"] = bool(flags & AEGP_LayerFlag_LOCKED);
        result["alpha"] = alpha * opacity.one_d / 25500.0;
        break;
    }
    if (renderStamp() != stamp) throw std::runtime_error("The AE project changed while picking. Capture a new preview.");
    return result;
}
} // namespace aemcp
