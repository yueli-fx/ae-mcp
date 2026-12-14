#include "host.hpp"
#include <algorithm>

namespace aemcp {
struct Plugin {
    Host host;
    Channel channel;
    bool polling{};
    Plugin(SPBasicSuite* basic, AEGP_PluginID id) : host(basic, id) {}
};

A_Err idle(AEGP_GlobalRefcon data, AEGP_IdleRefcon, A_long* sleep) noexcept {
    auto* plugin = reinterpret_cast<Plugin*>(data);
    if (!plugin || plugin->polling) return A_Err_NONE;
    plugin->polling = true;
    Cleanup done{[&] { plugin->polling = false; }};
    try {
        const bool busy = plugin->channel.poll([&](const Json& request) {
            return plugin->host.dispatch(request);
        });
        if (sleep) *sleep = std::min<A_long>(*sleep, busy ? 1 : 6);
        return A_Err_NONE;
    } catch (...) {
        return A_Err_GENERIC;
    }
}

A_Err unload(AEGP_GlobalRefcon data, AEGP_DeathRefcon) noexcept {
    delete reinterpret_cast<Plugin*>(data);
    return A_Err_NONE;
}
} // namespace aemcp

extern "C" DllExport A_Err EntryPointFunc(SPBasicSuite* basic, A_long, A_long,
                                          AEGP_PluginID id, AEGP_GlobalRefcon* data) {
    if (!basic || !data) return A_Err_GENERIC;
    *data = nullptr;
    try {
        auto plugin = std::make_unique<aemcp::Plugin>(basic, id);
        AE(plugin->host.hooks->AEGP_RegisterDeathHook(id, aemcp::unload, nullptr));
        AE(plugin->host.hooks->AEGP_RegisterIdleHook(id, aemcp::idle, nullptr));
        *data = reinterpret_cast<AEGP_GlobalRefcon>(plugin.release());
        return A_Err_NONE;
    } catch (...) {
        return A_Err_GENERIC;
    }
}
