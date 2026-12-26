#include "host.hpp"

namespace aemcp {
namespace {
void checkExpected(const Json& scope, const Json& snapshot) {
    if (!scope.contains("expected")) return;
    for (const auto& condition : scope.at("expected")) {
        bool matched = false;
        for (const auto& row : snapshot.at("rows")) {
            if (condition.at("layerId") != row.at("layerId") || condition.at("property") != row.at("property")) continue;
            const char* key = row.contains("value") ? "value" : "keys";
            if (matched || row.contains("skipped") || row.contains("unsupported") || row.contains("truncated") ||
                !row.contains(key) || row.at(key) != condition.at("value"))
                throw std::runtime_error("Observed property differs from expected value. Refresh before editing.");
            matched = true;
        }
        if (!matched) throw std::runtime_error("Expected property is outside the observed scope.");
    }
}
} // namespace

// Source-side preflight and SaveProjectToPath run in one main-thread request.
// No undo group, mutations, or script execution are permitted on this path.
Json Host::saveRehearsal(const Json& args, const std::string& session) {
    const auto c = findComp(integer(args.at("compId"), 1, INT32_MAX));
    const auto& changes = args.at("changes");
    if (changes.size() > 32) throw std::runtime_error("Rehearse up to 32 layers at a time.");
    Json progress = Json::object();
    try {
        preflight(c, changes, progress);
        if (args.contains("observe")) {
            const auto& scope = args.at("observe");
            if (scope.at("compId") != c.id) throw std::runtime_error("Observation targets a different composition.");
            checkExpected(scope, snapshot(c, scope, true));
        }
        if (args.contains("frameIndices")) {
            for (const auto& f : args.at("frameIndices")) sampleTime(c, {{"frame", f}});
        } else if (args.contains("times")) {
            for (const auto& t : args.at("times")) sampleTime(c, {{"time", t}});
        } else sampleTime(c, Json::object());
        Json ids = Json::array();
        for (const auto& edit : changes) ids.push_back(edit.at("layerId"));
        auto identity = layers(c, {{"limit", ids.size()}, {"layerIds", ids}, {"includeUsage", true}}, true);
        if (!identity.at("missingLayerIds").empty() || identity.at("renderStamp") != args.at("ifRenderStamp"))
            throw std::runtime_error("Source changed during preflight. Read ae_context again.");
        A_Boolean dirty{};
        AE(projects->AEGP_ProjectIsDirty(project, &dirty));
        checkpoint(args, session, false);
        A_Boolean after{};
        AE(projects->AEGP_ProjectIsDirty(project, &after));
        if (dirty != after || identity.at("renderStamp") != renderStamp())
            throw std::runtime_error("Source state changed while creating the rehearsal. Inspect the source and copy.");
        return {{"status", "saved"}, {"project", address}, {"identity", std::move(identity)}};
    } catch (const std::exception& e) {
        return {{"status", "failed"}, {"message", e.what()}, {"progress", progress}};
    }
}

// Resolve all IDs again after arbitrary JSX. No host handles survive the script.
Json Host::write(const Json& args, const std::string& session, bool scripted) {
    Json response = Json::object(), progress = Json::object(), scope;
    int compId{};
    const bool observe = args.contains("observe");
    bool started = false;
    try {
        if (observe) {
            scope = args.at("observe");
            compId = integer(scope.at("compId"), 1, INT32_MAX);
            if (!scripted && args.at("compId") != compId) throw std::runtime_error("Observation targets a different composition.");
            response["before"] = snapshot(findComp(compId), scope, true);
            if (!scope.contains("time")) scope["exact"] = response.at("before").at("sampleTime");
            checkExpected(scope, response.at("before"));
            if (args.contains("ifRenderStamp") && args.at("ifRenderStamp") != renderStamp())
                throw std::runtime_error("Render state changed during inspection.");
        }
        started = true;
        response.update(scripted ? script(args) : edit(findComp(integer(args.at("compId"), 1, INT32_MAX)), args, progress));
        response["status"] = "succeeded";
    } catch (const std::exception& e) {
        response["message"] = e.what();
        response["status"] = progress.value("writing", false) ? "partial" : "failed";
        if (scripted && started) response["sideEffects"] = "unknown";
    }
    if (!scripted) response["progress"] = progress;
    if (observe && started) {
        try {
            identify(session);
            if (args.at("project") != address) throw std::runtime_error("Project changed during the write.");
            response["after"] = snapshot(findComp(compId), scope, false);
        } catch (const std::exception& e) {
            response["observationError"] = e.what();
        }
    }
    return response;
}
} // namespace aemcp
