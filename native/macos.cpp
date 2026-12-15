#include "channel.hpp"
#include "unicode.hpp"
#include <CoreFoundation/CoreFoundation.h>
#include <Carbon/Carbon.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/un.h>
#include <fcntl.h>
#include <unistd.h>
#include <cerrno>
#include <cstring>
#include <stdexcept>

namespace aemcp {
static Text decode(const char* s, CFStringEncoding encoding) {
    auto value = CFStringCreateWithCString(nullptr, s, encoding);
    if (!value) throw std::runtime_error("Cannot decode text using the specified encoding.");
    auto n = CFStringGetLength(value);
    Text result(n + 1, 0);
    CFStringGetCharacters(value, CFRangeMake(0, n), result.data());
    CFRelease(value);
    return result;
}

Text utf16(const std::string& s) {
    if (s.find('\0') != std::string::npos) throw std::runtime_error("Text cannot contain NUL.");
    return decode(s.c_str(), kCFStringEncodingUTF8);
}

std::string effectLabel(const char* s) {
    return utf8(decode(s, GetApplicationTextEncoding()).data());
}

std::string utf8(const unsigned short* s) {
    const unsigned short* end = s;
    while (*end) ++end;
    auto value = CFStringCreateWithCharacters(nullptr, s, end - s);
    if (!value) throw std::runtime_error("Cannot read AE text.");
    std::string out(CFStringGetMaximumSizeForEncoding(end - s, kCFStringEncodingUTF8) + 1, 0);
    bool ok = CFStringGetCString(value, out.data(), out.size(), kCFStringEncodingUTF8);
    CFRelease(value);
    if (!ok) throw std::runtime_error("Cannot convert AE text.");
    out.resize(std::strlen(out.c_str()));
    return out;
}

namespace {
std::string appVersion() {
    auto value = CFBundleGetValueForInfoDictionaryKey(CFBundleGetMainBundle(),
        CFSTR("CFBundleShortVersionString"));
    char text[64]{};
    if (!value || CFGetTypeID(value) != CFStringGetTypeID() ||
        !CFStringGetCString(static_cast<CFStringRef>(value), text, sizeof(text), kCFStringEncodingUTF8))
        throw std::runtime_error("Cannot identify AE version.");
    auto end = std::strspn(text, "0123456789.");
    if (!end) throw std::runtime_error("Invalid AE version.");
    return std::string(text, end);
}

bool prepare(int fd) {
    return fcntl(fd, F_SETFL, O_NONBLOCK) == 0 && fcntl(fd, F_SETFD, FD_CLOEXEC) == 0;
}
int result(ssize_t n) {
    if (n > 0) return static_cast<int>(n);
    if (n < 0 && (errno == EAGAIN || errno == EWOULDBLOCK || errno == EINTR)) return 0;
    return -1;
}

class Socket final : public Endpoint {
    int listener{-1}, peer{-1};
    std::string path;
public:
    Socket() {
        session = sessionName(getpid(), appVersion());
        auto dir = "/tmp/yueli-aemcp-" + std::to_string(geteuid());
        struct stat st{};
        if ((mkdir(dir.c_str(), 0700) && errno != EEXIST) || lstat(dir.c_str(), &st) ||
            !S_ISDIR(st.st_mode) || st.st_uid != geteuid() || (st.st_mode & 077))
            throw std::runtime_error("AE socket directory is not private.");
        path = dir + "/Yueli.AEMCP.1." + session;
        sockaddr_un addr{};
        addr.sun_family = AF_UNIX;
        addr.sun_len = sizeof(addr);
        if (path.size() >= sizeof(addr.sun_path)) throw std::runtime_error("Socket path too long.");
        std::memcpy(addr.sun_path, path.c_str(), path.size() + 1);
        listener = socket(AF_UNIX, SOCK_STREAM, 0);
        if (listener < 0 || !prepare(listener) ||
            bind(listener, reinterpret_cast<sockaddr*>(&addr), sizeof(addr))) {
            if (listener >= 0) close(listener);
            throw std::runtime_error("Cannot create AE socket.");
        }
        if (chmod(path.c_str(), 0600) || listen(listener, 8)) {
            close(listener);
            unlink(path.c_str());
            throw std::runtime_error("Cannot listen on AE socket.");
        }
    }
    ~Socket() override {
        closeClient();
        close(listener);
        unlink(path.c_str());
    }
    bool acceptClient() override {
        peer = accept(listener, nullptr, nullptr);
        if (peer < 0) return false;
        uid_t uid{};
        gid_t gid{};
        int yes = 1;
        if (!prepare(peer) || getpeereid(peer, &uid, &gid) || uid != geteuid() ||
                setsockopt(peer, SOL_SOCKET, SO_NOSIGPIPE, &yes, sizeof(yes))) {
            closeClient();
            return false;
        }
        return true;
    }
    bool connected() override {
        char b{};
        return result(recv(peer, &b, 1, MSG_PEEK)) >= 0;
    }
    int receive(char* buffer, int size) override { return result(recv(peer, buffer, size, 0)); }
    int send(const char* buffer, int size) override { return result(::send(peer, buffer, size, 0)); }
    void closeClient() override {
        if (peer >= 0) close(peer);
        peer = -1;
    }
};
} // namespace

std::unique_ptr<Endpoint> listenLocal() { return std::make_unique<Socket>(); }
} // namespace aemcp
