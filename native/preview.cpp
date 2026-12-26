#include "host.hpp"
#include <algorithm>

namespace aemcp {
std::string Host::renderStamp() {
    AEGP_TimeStamp stamp{};
    AE(render->AEGP_GetCurrentTimestamp(&stamp));
    constexpr char digits[] = "0123456789abcdef";
    std::string result;
    for (unsigned char b : stamp.a) {
        result += digits[b >> 4];
        result += digits[b & 15];
    }
    return result;
}

Reply Host::preview(const Comp& c, const Json& args) {
    const auto stamp = renderStamp();
    const int edge = integer(args.at("maxEdge"), 64, 1920);
    auto t = sampleTime(c, args);
    AEGP_ProjBitDepth depth{};
    AE(projects->AEGP_GetProjectBitDepth(project, &depth));
    AEGP_ColorProfileP profile{};
    AE(colors->AEGP_GetNewWorkingSpaceColorProfile(id, c.handle, &profile));
    Cleanup releaseProfile{[&] { if (profile) colors->AEGP_DisposeColorProfile(profile); }};
    AEGP_MemHandle description{};
    if (profile) AE(colors->AEGP_GetNewColorProfileDescription(id, profile, &description));
    Json color = {{"format", "RGBA8 straight"}, {"workingSpace", read(description)},
                  {"projectBits", depth == AEGP_ProjBitDepth_8 ? 8 : depth == AEGP_ProjBitDepth_16 ? 16 : 32}};

    auto scale = static_cast<A_short>((std::max(c.width, c.height) + edge - 1) / edge);
    if (args.contains("layerId")) {
        const auto lid = integer(args.at("layerId"), 1, INT32_MAX);
        // A hidden or inactive layer can produce transparency without a checkout.
        Json renderMs = nullptr;
        auto pixels = isolatedFrame(c, lid, t, scale, renderMs);
        if (stamp != renderStamp()) throw std::runtime_error("The AE project changed during layer preview.");
        return {{{"width", (c.width + scale - 1) / scale}, {"height", (c.height + scale - 1) / scale},
                 {"time", seconds(t)}, {"sampleTime", timeJSON(t)}, {"frameDuration", timeJSON(c.frameDuration)},
                 {"compId", c.id}, {"layerId", lid}, {"renderMs", renderMs},
                 {"compWidth", c.width}, {"compHeight", c.height}, {"downsample", scale},
                 {"compName", describe(c).at("name")}, {"renderStamp", stamp}, {"color", color}},
                std::move(pixels)};
    }
    AEGP_RenderOptionsH opts{};
    AE(options->AEGP_NewFromItem(id, c.item, &opts));
    Cleanup dispose{[&] { options->AEGP_Dispose(opts); }};
    AE(options->AEGP_SetTime(opts, t));
    AE(options->AEGP_SetWorldType(opts, AEGP_WorldType_8));
    AE(options->AEGP_SetMatteMode(opts, AEGP_MatteMode_STRAIGHT));
    AE(options->AEGP_SetDownsampleFactor(opts, scale, scale));

    AEGP_FrameReceiptH receipt{};
    const auto start = std::chrono::steady_clock::now();
    AE(render->AEGP_RenderAndCheckoutFrame(opts, nullptr, nullptr, &receipt));
    const double renderMs = elapsedMs(start);
    if (!receipt) throw std::runtime_error("AE did not return a preview receipt.");
    Cleanup checkin{[&] { render->AEGP_CheckinFrame(receipt); }};
    AEGP_WorldH frame{};
    AE(render->AEGP_GetReceiptWorld(receipt, &frame));
    if (!frame) throw std::runtime_error("AE did not return preview pixels.");
    A_long width{}, height{};
    A_u_long stride{};
    PF_Pixel8* first{};
    AE(world->AEGP_GetSize(frame, &width, &height));
    AE(world->AEGP_GetRowBytes(frame, &stride));
    AE(world->AEGP_GetBaseAddr8(frame, &first));
    if (!first || width <= 0 || height <= 0 || width > edge || height > edge ||
        stride < static_cast<unsigned>(width) * sizeof(PF_Pixel8))
        throw std::runtime_error("Unexpected AE preview dimensions.");

    std::string pixels(static_cast<size_t>(width) * height * 4, '\0');
    char* dest = pixels.data();
    for (int y = 0; y < height; ++y) {
        const auto* row = reinterpret_cast<const PF_Pixel8*>(
            reinterpret_cast<const char*>(first) + size_t(y) * stride);
        for (int x = 0; x < width; ++x) {
            *dest++ = static_cast<char>(row[x].red);
            *dest++ = static_cast<char>(row[x].green);
            *dest++ = static_cast<char>(row[x].blue);
            *dest++ = static_cast<char>(row[x].alpha);
        }
    }
    if (stamp != renderStamp()) throw std::runtime_error("The AE project changed during preview. Capture again.");
    return {{{"width", width}, {"height", height}, {"time", seconds(t)}, {"compId", c.id},
             {"sampleTime", timeJSON(t)}, {"frameDuration", timeJSON(c.frameDuration)},
             {"compWidth", c.width}, {"compHeight", c.height}, {"downsample", scale}, {"renderMs", renderMs},
             {"compName", describe(c).at("name")}, {"renderStamp", stamp}, {"color", color}},
            std::move(pixels)};
}
} // namespace aemcp
