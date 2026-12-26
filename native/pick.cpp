#include "host.hpp"
#include <cmath>
#include <algorithm>

namespace aemcp {
namespace {
// AE renders continuously rasterized text and shapes into a cropped region of
// the comp. Ordinary AV receipts are in layer space, including masks/effects.
struct LayerPixels {
    A_LRect region;
    const PF_Pixel8* first;
    A_u_long stride;

    PF_Pixel8 at(double x, double y) const {
        if (!(x >= region.left && x < region.right && y >= region.top && y < region.bottom)) return {};
        const auto* row = reinterpret_cast<const PF_Pixel8*>(reinterpret_cast<const char*>(first) +
            size_t(y - region.top) * stride);
        return row[size_t(x - region.left)];
    }
};

template<class F>
void withLayerPixels(Host& host, const Comp& comp, AEGP_LayerH h, A_Time at, F use, Json* renderMs = nullptr) {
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
    AE(options->AEGP_SetMatteMode(opts, AEGP_MatteMode_STRAIGHT));
    AEGP_FrameReceiptH receipt{};
    const auto start = std::chrono::steady_clock::now();
    AE(host.render->AEGP_RenderAndCheckoutLayerFrame(opts, nullptr, nullptr, &receipt));
    const double elapsed = elapsedMs(start);
    if (!receipt) throw std::runtime_error("AE did not return a layer render receipt.");
    Cleanup release{[&] { host.render->AEGP_CheckinFrame(receipt); }};
    if (renderMs) *renderMs = elapsed;
    AEGP_WorldH frame{};
    AE(host.render->AEGP_GetReceiptWorld(receipt, &frame));
    // A successful checkout of an empty or off-screen layer has no world.
    // Calling GetRenderedRegion on that receipt can terminate After Effects.
    if (!frame) return;
    A_LRect region{};
    AE(host.render->AEGP_GetRenderedRegion(receipt, &region));
    A_long width{}, height{};
    A_u_long stride{};
    PF_Pixel8* first{};
    AE(host.world->AEGP_GetSize(frame, &width, &height));
    AE(host.world->AEGP_GetRowBytes(frame, &stride));
    AE(host.world->AEGP_GetBaseAddr8(frame, &first));
    if (!first || width != region.right - region.left || height != region.bottom - region.top ||
        stride < size_t(width) * sizeof(PF_Pixel8)) throw std::runtime_error("Unexpected AE layer pixel region.");
    use(LayerPixels{region, first, stride});
}

const char* isolationLimit(Host& host, AEGP_LayerH h, AEGP_ObjectType type,
                           AEGP_LayerFlags flags, AEGP_CompFlags compFlags) {
    A_Boolean planar{}, matte{};
    AEGP_LayerTransferMode transfer{};
    AE(host.layer->AEGP_IsLayer2D(h, &planar));
    AE(host.layer->AEGP_DoesLayerHaveTrackMatte(h, &matte));
    AE(host.layer->AEGP_GetLayerTransferMode(h, &transfer));
    const char* reason = nullptr;
    if (!planar) reason = "3d";
    else if (matte) reason = "trackMatte";
    else if (flags & AEGP_LayerFlag_ADJUSTMENT_LAYER) reason = "adjustment";
    else if (type == AEGP_ObjectType_AV && flags & AEGP_LayerFlag_COLLAPSE) reason = "collapsed";
    else if ((flags & AEGP_LayerFlag_MOTION_BLUR) && (compFlags & AEGP_CompFlag_ENABLE_MOTION_BLUR)) reason = "motionBlur";
    else if (transfer.mode != PF_Xfer_IN_FRONT || transfer.flags & AEGP_TransferFlag_PRESERVE_ALPHA) reason = "blending";
    return reason;
}

// AV receipts use layer coordinates. Text and shape receipts already use
// composition coordinates. Share this mapping with pixel picking.
struct LayerMap {
    double xx{1}, xy{}, yx{}, yy{1}, tx{}, ty{};
    bool valid{true};
    LayerMap(Host& host, AEGP_LayerH h, AEGP_ObjectType type, A_Time at) {
        if (type != AEGP_ObjectType_AV) return;
        A_Matrix4 m{};
        AE(host.layer->AEGP_GetLayerToWorldXform(h, &at, &m));
        const double a = m.mat[0][0], b = m.mat[0][1], u = m.mat[1][0], v = m.mat[1][1];
        const auto det = a*v - b*u;
        if (det == 0) { valid = false; return; }
        xx = v/det; xy = -u/det; yx = -b/det; yy = a/det;
        tx = m.mat[3][0]; ty = m.mat[3][1];
        if (!std::isfinite(xx+xy+yx+yy+tx+ty)) throw std::runtime_error("Invalid layer transform.");
    }
    PF_Pixel8 sample(const LayerPixels& pixels, double x, double y) const {
        x -= tx; y -= ty;
        return pixels.at(xx*x + xy*y, yx*x + yy*y);
    }
};
} // namespace

// Preview an individual 2D layer without toggling solo, visibility or selection.
// Downsample straight RGBA using alpha-weighted colors on a bounded sample grid.
std::string Host::isolatedFrame(const Comp& c, int lid, A_Time at, int scale, Json& renderMs) {
    AEGP_LayerH h{};
    if (layer->AEGP_GetLayerFromLayerID(c.handle, lid, &h) || !h || layerID(h) != lid)
        throw std::runtime_error("Layer not found in this composition. Refresh ae_layers.");
    AEGP_ObjectType type{};
    AEGP_LayerFlags flags{};
    AEGP_CompFlags compFlags{};
    AE(layer->AEGP_GetLayerObjectType(h, &type));
    AE(layer->AEGP_GetLayerFlags(h, &flags));
    AE(comps->AEGP_GetCompFlags(c.handle, &compFlags));
    if (type == AEGP_ObjectType_LIGHT || type == AEGP_ObjectType_CAMERA ||
        flags & (AEGP_LayerFlag_GUIDE_LAYER | AEGP_LayerFlag_NULL_LAYER))
        throw std::runtime_error("Choose a renderable 2D layer.");
    if (const auto reason = isolationLimit(*this, h, type, flags, compFlags))
        throw std::runtime_error(std::string("Cannot isolate this layer: ") + reason + ". Preview the full composition.");
    const auto width = (c.width + scale - 1) / scale, height = (c.height + scale - 1) / scale;
    std::string result(size_t(width) * height * 4, '\0');
    A_Boolean enabled{}, active{};
    AE(layer->AEGP_IsLayerVideoReallyOn(h, &enabled));
    AE(layer->AEGP_IsVideoActive(h, AEGP_LTimeMode_CompTime, &at, &active));
    if (!enabled || !active) return result;
    AEGP_StreamVal2 opacity{};
    AE(streams->AEGP_GetLayerStreamValue(h, AEGP_LayerStream_OPACITY, AEGP_LTimeMode_CompTime,
                                        &at, false, &opacity, nullptr));
    const auto coverage = std::clamp(opacity.one_d / 100.0, 0.0, 1.0);
    LayerMap map(*this, h, type, at);
    if (!map.valid || coverage <= 0) return result;
    withLayerPixels(*this, c, h, at, [&](const LayerPixels& pixels) {
        auto* dest = result.data();
        for (int y = 0; y < height; ++y) {
            const int dy = std::min<int>(scale, c.height - y*scale), ny = std::min(4, dy);
            for (int x = 0; x < width; ++x) {
                const int dx = std::min<int>(scale, c.width - x*scale), nx = std::min(4, dx);
                unsigned r{}, g{}, b{}, a{};
                for (int j = 0; j < ny; ++j) for (int i = 0; i < nx; ++i) {
                    const auto p = map.sample(pixels, x*scale + (i+0.5)*dx/nx, y*scale + (j+0.5)*dy/ny);
                    r += p.red*p.alpha; g += p.green*p.alpha; b += p.blue*p.alpha; a += p.alpha;
                }
                if (a) {
                    dest[0] = char((r + a/2)/a);
                    dest[1] = char((g + a/2)/a);
                    dest[2] = char((b + a/2)/a);
                    dest[3] = char(std::lround(coverage*a/(nx*ny)));
                }
                dest += 4;
            }
        }
    }, &renderMs);
    return result;
}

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
        const auto reason = isolationLimit(*this, h, type, flags, compFlags);
        if (reason) {
            result["status"] = "unsupported";
            result["reason"] = reason;
            result["blockingLayerId"] = layerID(h);
            break;
        }
        LayerMap map(*this, h, type, at);
        if (!map.valid) continue;
        int alpha = 0;
        withLayerPixels(*this, c, h, at, [&](const LayerPixels& pixels) {
            alpha = map.sample(pixels, px + 0.5, py + 0.5).alpha;
        });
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
