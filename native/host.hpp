#pragma once

#include "channel.hpp"
#include "unicode.hpp"
#include "AEConfig.h"
#include "entry.h"
#include "AE_GeneralPlug.h"
#include "SPBasic.h"
#include <stdexcept>
#include <vector>

namespace aemcp {
inline void check(A_Err error, const char* call) {
    if (error) throw std::runtime_error(std::string(call) + " failed (AE error " + std::to_string(error) + ").");
}
#define AE(call) ::aemcp::check((call), #call)

// SDK suites have independent, frozen ABI versions. Acquire each on first use.
// An unavailable suite fails that operation without invoking the script engine.
template<class T> class Suite {
    SPBasicSuite* basic;
    const char* name;
    int32_t version;
    const T* table{};
public:
    Suite(SPBasicSuite* b, const char* n, int32_t v) : basic(b), name(n), version(v) {}
    Suite(const Suite&) = delete;
    ~Suite() { if (table) basic->ReleaseSuite(name, version); }
    const T* operator->() {
        if (!table) {
            const void* ptr{};
            if (basic->AcquireSuite(name, version, &ptr) != kSPNoError || !ptr)
                throw std::runtime_error(std::string("This AE host lacks ") + name +
                                         " ABI " + std::to_string(version) + ".");
            table = static_cast<const T*>(ptr);
        }
        return table;
    }
};

template<class F> struct Cleanup {
    F run;
    ~Cleanup() { run(); }
};
template<class F> Cleanup(F) -> Cleanup<F>;

struct Comp {
    AEGP_ItemH item{};
    AEGP_CompH handle{};
    A_long id{}, width{}, height{}, count{};
    A_Time now{}, duration{}, frameDuration{};
    double fps{};
};

double seconds(A_Time t);
inline double elapsedMs(std::chrono::steady_clock::time_point start) {
    return std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - start).count();
}
A_Time asTime(double seconds);
Json timeJSON(A_Time t);
A_Time compTime(const Comp& comp, double value);
A_Time sampleTime(const Comp& comp, const Json& args);
int integer(const Json& value, int first, int last);
double number(const Json& value, double first, double last);

class Host {
    SPBasicSuite* basic;
    AEGP_ProjectH project{};
    AEGP_ItemH root{};
    std::string projectPath, address;
    unsigned long generation{};

    void identify(const std::string& session);
    Json inspect(const Json& args, bool track = false);
    Comp compFrom(AEGP_ItemH item);
    Comp findComp(int compId);
    Json describe(const Comp& comp);
    Json createComp(const Json& args);
    Json layers(const Comp& comp, const Json& args, bool focus, bool track = false);
    Json pick(const Comp& comp, const Json& args);
    Json dependencies(const Comp& comp, const Json& args, Json* focus = nullptr);
    Json impactSnapshot();
    Json motionCues(const Comp& comp, const Json& args);
    Json effectCatalog(const Json& args);
    Json layerEffects(const Comp& comp, const Json& args);
    Json checkpoint(const Json& args, const std::string& session, bool open);
    std::string renderStamp();
    Json addText(const Comp& comp, const Json& args);
    std::vector<AEGP_LayerH> preflight(const Comp& comp, const Json& changes, Json& progress);
    Json edit(const Comp& comp, const Json& args, Json& progress);
    Json saveRehearsal(const Json& args, const std::string& session);
    Json snapshot(const Comp& comp, const Json& scope, bool writing);
    Json write(const Json& args, const std::string& session, bool scripted);
    Reply preview(const Comp& comp, const Json& args);
    std::string isolatedFrame(const Comp& comp, int layerId, A_Time at, int scale, Json& renderMs);
    Json script(const Json& args);
    Json change(const char* label, const std::function<Json()>& run);
    A_long layerID(AEGP_LayerH layer);

public:
    Host(SPBasicSuite* b, AEGP_PluginID plugin) : basic(b), id(plugin) {}
    Reply dispatch(const Json& request);
    std::string read(AEGP_MemHandle h, bool unicode = true);
    const AEGP_PluginID id;
#define SUITE(name, v, field) Suite<AEGP_##name##Suite##v> field{basic, kAEGP##name##Suite, kAEGP##name##SuiteVersion##v}
    SUITE(Register, 5, hooks);
    SUITE(Utility, 6, utility);
    SUITE(Proj, 6, projects);
    SUITE(ColorSettings, 3, colors);
    SUITE(Item, 9, items);
    SUITE(Comp, 11, comps);
    SUITE(Memory, 1, memory);
    SUITE(Layer, 8, layer);
    SUITE(Collection, 2, selection);
    SUITE(Stream, 5, streams);
    SUITE(DynamicStream, 4, dynamic);
    SUITE(Keyframe, 4, keys);
    SUITE(TextDocument, 1, text);
    SUITE(RenderOptions, 4, options);
    SUITE(LayerRenderOptions, 2, layerOptions);
    SUITE(Effect, 4, effects);
    SUITE(Render, 5, render);
    SUITE(World, 3, world);
#undef SUITE
};
} // namespace aemcp
