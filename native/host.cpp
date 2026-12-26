#include "host.hpp"
#include <cmath>
#include <filesystem>
#include <numeric>

namespace aemcp {

std::string Host::read(AEGP_MemHandle h, bool unicode) {
    if (!h) return {};
    Cleanup free{[&] { memory->AEGP_FreeMemHandle(h); }};
    void* bytes{};
    AE(memory->AEGP_LockMemHandle(h, &bytes));
    Cleanup unlock{[&] { memory->AEGP_UnlockMemHandle(h); }};
    if (!bytes) return {};
    if (!unicode) return static_cast<const char*>(bytes);
    return utf8(static_cast<const A_UTF16Char*>(bytes));
}

double seconds(A_Time t) { return t.scale ? double(t.value) / t.scale : 0; }

A_Time asTime(double value) {
    if (!std::isfinite(value) || value < 0 || value > 10800)
        throw std::runtime_error("Time must be between 0 and 10800 seconds.");
    return {static_cast<A_long>(std::llround(value * 120000)), 120000};
}

double number(const Json& v, double first, double last) {
    if (!v.is_number() || !(v.get<double>() >= first && v.get<double>() <= last))
        throw std::runtime_error("Expected a number in [" + std::to_string(first) +
                                 ", " + std::to_string(last) + "].");
    return v.get<double>();
}

Json timeJSON(A_Time t) { return {{"value", t.value}, {"scale", t.scale}}; }

// Use AE's actual frame duration. Frame zero is the composition start,
// independent of the project's display timecode.
static A_Time atFrame(const Comp& c, int frame) {
    const auto step = c.frameDuration;
    const auto ticks = static_cast<int64_t>(frame) * step.value;
    const auto divisor = std::gcd(ticks, static_cast<int64_t>(step.scale));
    if (frame < 0 || ticks / divisor > INT32_MAX)
        throw std::runtime_error("Frame outside the composition time range.");
    return {static_cast<A_long>(ticks / divisor), static_cast<A_u_long>(step.scale / divisor)};
}

A_Time compTime(const Comp& c, double value) {
    // A preview time passed to pick_layer must resolve to the same frame.
    // Preserve intentional subframes away from the exact boundary.
    const auto step = seconds(c.frameDuration);
    const auto nearest = std::llround(value / step);
    if (nearest >= 0 && nearest <= INT32_MAX && std::abs(nearest * step - value) < 1e-9)
        return atFrame(c, static_cast<int>(nearest));
    return asTime(value);
}

A_Time sampleTime(const Comp& c, const Json& args) {
    if (int(args.contains("time")) + int(args.contains("frame")) + int(args.contains("exact")) > 1)
        throw std::runtime_error("Specify one sample time.");
    auto t = c.now;
    if (args.contains("exact")) {
        const auto& exact = args.at("exact");
        t.value = integer(exact.at("value"), 0, INT32_MAX);
        t.scale = static_cast<A_u_long>(number(exact.at("scale"), 1, UINT32_MAX));
        if (t.scale != exact.at("scale")) throw std::runtime_error("Invalid time scale.");
    } else if (args.contains("frame")) {
        t = atFrame(c, integer(args.at("frame"), 0, INT32_MAX));
    } else if (args.contains("time")) {
        t = compTime(c, number(args.at("time"), 0, seconds(c.duration)));
    }
    if (seconds(t) < 0 || seconds(t) >= seconds(c.duration))
        throw std::runtime_error("Choose a time within the composition, before its end.");
    return t;
}

int integer(const Json& v, int first, int last) {
    if (!v.is_number_integer()) throw std::runtime_error("Expected an integer.");
    return static_cast<int>(number(v, first, last));
}

void Host::identify(const std::string& session) {
    A_long count{};
    AE(projects->AEGP_GetNumProjects(&count));
    if (count != 1) throw std::runtime_error("Open a project in this AE instance first.");
    AEGP_ProjectH current{};
    AEGP_ItemH folder{};
    AEGP_MemHandle file{};
    AE(projects->AEGP_GetProjectByIndex(0, &current));
    AE(projects->AEGP_GetProjectRootFolder(current, &folder));
    AE(projects->AEGP_GetProjectPath(current, &file));
    auto path = read(file);
    if (address.empty() || project != current || root != folder || path != projectPath) {
        project = current;
        root = folder;
        projectPath = path;
        address = session + "/" + std::to_string(++generation);
    }
}

Comp Host::compFrom(AEGP_ItemH item) {
    Comp c;
    c.item = item;
    AE(items->AEGP_GetItemID(item, &c.id));
    AE(comps->AEGP_GetCompFromItem(item, &c.handle));
    AE(items->AEGP_GetItemDimensions(item, &c.width, &c.height));
    AE(items->AEGP_GetItemCurrentTime(item, &c.now));
    AE(items->AEGP_GetItemDuration(item, &c.duration));
    AE(comps->AEGP_GetCompFramerate(c.handle, &c.fps));
    AE(comps->AEGP_GetCompFrameDuration(c.handle, &c.frameDuration));
    if (c.frameDuration.value <= 0 || !c.frameDuration.scale)
        throw std::runtime_error("AE returned an invalid composition frame duration.");
    AE(layer->AEGP_GetCompNumLayers(c.handle, &c.count));
    return c;
}

Comp Host::findComp(int compId) {
    AEGP_ItemH item{};
    AE(items->AEGP_GetFirstProjItem(project, &item));
    while (item) {
        A_long current{};
        AE(items->AEGP_GetItemID(item, &current));
        if (current == compId) {
            AEGP_ItemType type{};
            AE(items->AEGP_GetItemType(item, &type));
            if (type == AEGP_ItemType_COMP) return compFrom(item);
            break;
        }
        AE(items->AEGP_GetNextProjItem(project, item, &item));
    }
    throw std::runtime_error("Composition not found in this project. Refresh ae_project.");
}

Json Host::describe(const Comp& c) {
    AEGP_MemHandle name{};
    AE(items->AEGP_GetItemName(id, c.item, &name));
    return {{"id", c.id}, {"type", "comp"}, {"name", read(name)}, {"width", c.width},
            {"height", c.height}, {"duration", seconds(c.duration)}, {"fps", c.fps},
            {"time", seconds(c.now)}, {"layerCount", c.count}};
}

Json Host::inspect(const Json& args, bool track) {
    int start = track ? 0 : integer(args.at("offset"), 0, INT32_MAX);
    int limit = track ? 2000 : integer(args.at("limit"), 1, 200);
    const auto stamp = track ? renderStamp() : std::string{};
    const int watch = track && args.contains("watchCompId") ? integer(args.at("watchCompId"), 1, INT32_MAX) : 0;
    A_Boolean dirty{};
    AE(projects->AEGP_ProjectIsDirty(project, &dirty));
    AEGP_ItemH active{};
    AE(items->AEGP_GetActiveItem(&active));
    Json result = {{"project", address}, {"path", projectPath}, {"modified", bool(dirty)},
                   {"pluginVersion", YUELI_VERSION}, {"items", Json::array()}};
    if (active && active != root) {
        A_long current{};
        AE(items->AEGP_GetItemID(active, &current));
        result["activeItemId"] = current;
    }
    int total = 0;
    AEGP_ItemH item{};
    AE(items->AEGP_GetFirstProjItem(project, &item));
    while (item) {
        if (item != root && total++ >= start && limit > 0) {
            --limit;
            AEGP_ItemType type{};
            AE(items->AEGP_GetItemType(item, &type));
            Json record;
            if (type == AEGP_ItemType_COMP) {
                auto comp = compFrom(item);
                record = describe(comp);
                if (watch && comp.id == watch) {
                    if (comp.count > 200) throw std::runtime_error("Layer tracking supports up to 200 layers. Track project items only.");
                    comp.now = asTime(0);
                    result["watchedLayers"] = layers(comp, {{"offset", 0}, {"limit", 200}}, false, true).at("layers");
                }
            } else {
                A_long itemId{};
                AEGP_MemHandle name{};
                AE(items->AEGP_GetItemID(item, &itemId));
                AE(items->AEGP_GetItemName(id, item, &name));
                record = {{"id", itemId}, {"name", read(name)},
                          {"type", type == AEGP_ItemType_FOLDER ? "folder" : "footage"}};
            }
            AEGP_ItemH parent{};
            AE(items->AEGP_GetItemParentFolder(item, &parent));
            if (parent && parent != root) {
                A_long parentId{};
                AE(items->AEGP_GetItemID(parent, &parentId));
                record["parentId"] = parentId;
            }
            result["items"].push_back(std::move(record));
        }
        AE(items->AEGP_GetNextProjItem(project, item, &item));
    }
    result["itemCount"] = total;
    if (track) {
        if (total > 2000) throw std::runtime_error("Tracking supports up to 2000 items. Use paged ae_project without tracking.");
        if (stamp != renderStamp()) throw std::runtime_error("Project changed during inspection. Read ae_project again.");
        result["renderStamp"] = stamp;
    }
    return result;
}

Json Host::change(const char* label, const std::function<Json()>& run) {
    AE(utility->AEGP_StartUndoGroup(label));
    Json result;
    try {
        result = run();
    } catch (const std::exception& e) {
        utility->AEGP_EndUndoGroup();
        throw std::runtime_error(std::string(e.what()) +
            " AE may have applied part of this change. Inspect it before retrying or using Undo.");
    }
    AE(utility->AEGP_EndUndoGroup());
    return result;
}

Json Host::createComp(const Json& args) {
    auto name = utf16(args.at("name").get<std::string>());
    if (name.size() < 2 || name.size() > 256) throw std::runtime_error("Use a 1-255 character name.");
    auto width = integer(args.at("width"), 4, 30000);
    auto height = integer(args.at("height"), 4, 30000);
    double rate = number(args.at("fps"), 1, 99);
    auto duration = asTime(number(args.at("duration"), 1.0 / rate, 10800));
    const A_Ratio aspect{1, 1}, fps{static_cast<A_long>(std::round(rate * 10000)), 10000};
    return change("AE MCP: Create composition", [&] {
        AEGP_CompH comp{};
        AEGP_ItemH item{};
        AE(comps->AEGP_CreateComp(root, name.data(), width, height, &aspect, &duration, &fps, &comp));
        AE(comps->AEGP_GetItemFromComp(comp, &item));
        return describe(compFrom(item));
    });
}

Json Host::script(const Json& args) {
    A_Boolean available{};
    AE(utility->AEGP_IsScriptingAvailable(&available));
    if (!available) throw std::runtime_error("AE scripting engine is unavailable.");
    // Eval a quoted source string so syntax errors and runtime exceptions report
    // line numbers in the original script, without a modal ExtendScript dialog.
    auto source = args.at("source").dump(-1, ' ', true);
    auto wrapped = "(function(){try{var v=eval(" + source +
        ");return 'OK\\n'+String(v);}catch(e){return 'ERROR\\n'+(e.line||0)+'\\n'+String(e);}})()";
    return change("AE MCP: Run script", [&] {
        AEGP_MemHandle value{}, error{};
        auto code = utility->AEGP_ExecuteScript(id, wrapped.c_str(), false, &value, &error);
        auto details = read(error, false);
        auto reply = read(value, false);
        if (!details.empty()) throw std::runtime_error(details);
        check(code, "AEGP_ExecuteScript");
        if (reply.compare(0, 6, "ERROR\n") == 0) {
            auto end = reply.find('\n', 6);
            throw std::runtime_error("ExtendScript line " + reply.substr(6, end - 6) +
                                     ": " + reply.substr(end + 1));
        }
        if (reply.compare(0, 3, "OK\n") != 0)
            throw std::runtime_error("Unexpected script reply. Review project state.");
        return Json{{"result", reply.substr(3)}};
    });
}

// SaveProjectToPath writes a copy, without Save As's change of document.
// The service owns the directory and supplies a fresh, private filename.
Json Host::checkpoint(const Json& args, const std::string& session, bool open) {
    auto path = args.at("path").get<std::string>();
    auto file = std::filesystem::u8path(path);
    auto name = utf16(path);
    if (!file.is_absolute() || file.extension() != ".aep")
        throw std::runtime_error("A project copy requires an absolute .aep path.");
    A_Boolean dirty{};
    AE(projects->AEGP_ProjectIsDirty(project, &dirty));
    if (open) {
        if (dirty) throw std::runtime_error("Save the active AE project before opening a restored copy.");
        if (!std::filesystem::is_regular_file(file)) throw std::runtime_error("The restored file is unavailable.");
        AEGP_ProjectH opened{};
        AE(projects->AEGP_OpenProjectFromPath(name.data(), &opened));
        identify(session);
        if (project != opened || !std::filesystem::equivalent(file, std::filesystem::u8path(projectPath)))
            throw std::runtime_error("AE did not confirm the restored file. Check the active project.");
        AE(projects->AEGP_ProjectIsDirty(project, &dirty));
    } else {
        if (std::filesystem::exists(file)) throw std::runtime_error("The checkpoint already exists.");
        AE(projects->AEGP_SaveProjectToPath(project, name.data()));
        identify(session);
        if (address != args.at("project"))
            throw std::runtime_error("AE switched documents during the copy. Check the active project.");
    }
    return {{"project", address}, {"path", projectPath}, {"modified", bool(dirty)}};
}

Reply Host::dispatch(const Json& req) {
    AEGP_ErrReportState state{};
    AE(utility->AEGP_StartQuietErrors(&state));
    Cleanup restore{[&] { utility->AEGP_EndQuietErrors(false, &state); }};
    const auto& op = req.at("op");
    const auto& args = req.at("args");
    identify(req.at("session").get<std::string>());
    if (op == "project") return {inspect(args), {}};
    if (op == "project_changes_v6") return {inspect(args, true), {}};
    if (args.at("project") != address)
        throw std::runtime_error("The AE project changed. Re-read ae_project before continuing.");
    if (args.contains("ifRenderStamp") && args.at("ifRenderStamp") != renderStamp())
        throw std::runtime_error("The AE project changed since inspection. Nothing was applied. Read ae_context again.");
    if (op == "create_comp") return {createComp(args), {}};
    if (op == "rehearse_save_v6")
        return {saveRehearsal(args, req.at("session").get<std::string>()), {}};
    if (op == "rehearse_open_v6") {
        // Recheck at the point of switching, even if the client saw a blank
        // instance earlier. Never replace an existing, saved or dirty project.
        if (!projectPath.empty() || inspect({{"offset", 0}, {"limit", 1}}).at("itemCount") != 0)
            throw std::runtime_error("Rehearsal requires an empty, untitled destination project.");
        return {checkpoint(args, req.at("session").get<std::string>(), true), {}};
    }
    if (op == "rehearse_apply_v6") {
        const auto copy = findComp(integer(args.at("compId"), 1, INT32_MAX));
        A_Boolean dirty{};
        AE(projects->AEGP_ProjectIsDirty(project, &dirty));
        if (dirty || projectPath.empty() || !args.contains("ifRenderStamp") || seconds(copy.now) != args.at("playhead") ||
            !std::filesystem::equivalent(std::filesystem::u8path(projectPath),
                                         std::filesystem::u8path(args.at("path").get<std::string>())))
            throw std::runtime_error("Rehearsal copy changed. No edit was applied.");
        return {write(args, req.at("session").get<std::string>(), false), {}};
    }
    if (op == "script_v6" || op == "edit_v6")
        return {write(args, req.at("session").get<std::string>(), op == "script_v6"), {}};
    if (op == "checkpoint" || op == "open_checkpoint")
        return {checkpoint(args, req.at("session").get<std::string>(), op == "open_checkpoint"), {}};
    if (op == "effects" && !args.contains("compId")) return {effectCatalog(args), {}};
    auto comp = findComp(integer(args.at("compId"), 1, INT32_MAX));
    if (op == "effects") return {layerEffects(comp, args), {}};
    if (op == "dependencies") return {dependencies(comp, args), {}};
    if (op == "impact_v6") return {impactSnapshot(), {}};
    if (op == "motion_cues_v6") return {motionCues(comp, args), {}};
    if (op == "pick_layer") return {pick(comp, args), {}};
    if (op == "context_v6") {
        auto result = layers(comp, args, true);
        result["snapshot"] = snapshot(comp, args.at("observe"), false);
        return {std::move(result), {}};
    }
    if (op == "layers" || op == "context") return {layers(comp, args, op == "context"), {}};
    if (op == "preview_layer_v6" && !args.contains("layerId")) throw std::runtime_error("Missing layer ID.");
    if (op == "preview" || op == "preview_layer_v6") {
        const auto start = std::chrono::steady_clock::now();
        auto reply = preview(comp, args);
        reply.data["pluginMs"] = elapsedMs(start);
        return reply;
    }
    if (op == "add_text") return {addText(comp, args), {}};
    throw std::runtime_error("Unknown AE operation.");
}
} // namespace aemcp
