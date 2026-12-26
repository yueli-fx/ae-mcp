#include "channel.hpp"
#include <algorithm>
#include <array>
#include <random>

namespace aemcp {
namespace {
constexpr size_t maxJson = 4 * 1024 * 1024;
std::string frame(Reply reply) {
    reply.data["pixelBytes"] = reply.rgba.size();
    auto body = reply.data.dump(-1, ' ', false, Json::error_handler_t::replace);
    if (body.size() > maxJson) throw std::runtime_error("Reply exceeds 4 MiB. Narrow the request.");
    const auto n = static_cast<unsigned>(body.size());
    std::string wire{char(n >> 24), char(n >> 16), char(n >> 8), char(n)};
    wire += body;
    wire += reply.rgba;
    return wire;
}
} // namespace

std::string sessionName(unsigned long pid, const std::string& version) {
    std::random_device random;
    std::string name = std::to_string(pid) + "-" + version + "-";
    for (int i = 0; i < 16; ++i) name += "0123456789abcdef"[random() & 15];
    return name;
}

void Channel::reset() {
    endpoint->closeClient();
    active = false;
    request.clear();
    response.clear();
    expected = 4;
    sent = 0;
}

bool Channel::readRequest() {
    std::array<char, 65536> block;
    while (request.size() < expected) {
        const int n = endpoint->receive(block.data(),
            static_cast<int>(std::min(block.size(), expected - request.size())));
        if (n < 0) { reset(); return false; }
        if (!n) return false;
        progress = Clock::now();
        request.append(block.data(), n);
        if (expected == 4 && request.size() == 4) {
            size_t len = 0;
            for (unsigned char c : request) len = (len << 8) | c;
            if (!len || len > maxJson) { reset(); return false; }
            expected += len;
        }
    }
    return true;
}

void Channel::writeReply() {
    while (sent < response.size()) {
        int n = endpoint->send(response.data() + sent,
            static_cast<int>(std::min<size_t>(65536, response.size() - sent)));
        if (n < 0) { reset(); return; }
        if (!n) return;
        progress = Clock::now();
        sent += n;
    }
    // DisconnectNamedPipe discards unread bytes. Release only after the client
    // has read its frame and closed the connection.
    if (!endpoint->connected()) reset();
}

bool Channel::poll(const std::function<Reply(const Json&)>& dispatch) {
    if (!active) {
        if (!endpoint->acceptClient()) return false;
        active = true;
        progress = Clock::now();
    }
    if (Clock::now() - progress > std::chrono::seconds(5)) {
        reset();
        return false;
    }
    if (response.empty()) {
        if (!readRequest()) return active;
        bool executed = false;
        try {
            auto message = Json::parse(request.begin() + 4, request.end());
            if (message.at("session") != session()) throw std::runtime_error("Wrong AE session.");
            if (!endpoint->connected()) { reset(); return false; }
            auto reply = dispatch(message);
            executed = true;
            response = frame(reply);
        } catch (const std::exception& e) {
            response = frame({{{"error", e.what()}, {"uncertain", executed}}, {}});
        }
        progress = Clock::now();
    }
    writeReply();
    return active;
}
} // namespace aemcp
