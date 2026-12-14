#pragma once

#include <nlohmann/json.hpp>
#include <chrono>
#include <cstddef>
#include <functional>
#include <memory>
#include <string>

namespace aemcp {
using Json = nlohmann::json;
struct Reply {
    Json data;
    std::string rgba;
};

// Each connection carries one request. All platform methods are nonblocking.
// Zero bytes means "try on next idle", negative means "disconnected".
struct Endpoint {
    std::string session;
    virtual ~Endpoint() = default;
    virtual bool acceptClient() = 0;
    virtual bool connected() = 0;
    virtual int receive(char* buffer, int size) = 0;
    virtual int send(const char* buffer, int size) = 0;
    virtual void closeClient() = 0;
};

std::unique_ptr<Endpoint> listenLocal();
std::string sessionName(unsigned long pid, const std::string& version);

class Channel {
    using Clock = std::chrono::steady_clock;
    std::unique_ptr<Endpoint> endpoint = listenLocal();
    std::string request, response;
    size_t expected = 4, sent = 0;
    bool active = false;
    Clock::time_point progress{};

    void reset();
    bool readRequest();
    void writeReply();

public:
    const std::string& session() const { return endpoint->session; }
    bool poll(const std::function<Reply(const Json&)>& dispatch);
};
} // namespace aemcp
