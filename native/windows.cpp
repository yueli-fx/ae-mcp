#include "channel.hpp"
#include "unicode.hpp"
#include <windows.h>
#include <sddl.h>
#include <stdexcept>
#include <vector>

namespace aemcp {
static Text decode(const char* s, UINT codePage) {
    const auto n = MultiByteToWideChar(codePage, MB_ERR_INVALID_CHARS, s, -1, nullptr, 0);
    std::wstring wide(n, 0);
    if (!n || !MultiByteToWideChar(codePage, MB_ERR_INVALID_CHARS, s, -1, wide.data(), n))
        throw std::runtime_error("Cannot decode text using the specified code page.");
    return Text(wide.begin(), wide.end());
}

Text utf16(const std::string& s) {
    if (s.find('\0') != std::string::npos) throw std::runtime_error("Text cannot contain NUL.");
    return decode(s.c_str(), CP_UTF8);
}

std::string effectLabel(const char* s) {
    return utf8(decode(s, CP_OEMCP).data());
}

std::string utf8(const unsigned short* s) {
    const unsigned short* end = s;
    while (*end) ++end;
    std::wstring wide(s, end);
    const auto n = WideCharToMultiByte(CP_UTF8, 0, wide.c_str(), -1, nullptr, 0, nullptr, nullptr);
    std::string out(n, 0);
    if (!n || !WideCharToMultiByte(CP_UTF8, 0, wide.c_str(), -1, out.data(), n, nullptr, nullptr))
        throw std::runtime_error("Cannot decode AE text.");
    out.pop_back();
    return out;
}

namespace {
std::string appVersion() {
    wchar_t exe[32768]{};
    DWORD unused{};
    if (!GetModuleFileNameW(nullptr, exe, 32768)) throw std::runtime_error("Missing AE path.");
    std::vector<char> bytes(GetFileVersionInfoSizeW(exe, &unused));
    VS_FIXEDFILEINFO* info = nullptr;
    UINT size{};
    if (bytes.empty() ||
        !GetFileVersionInfoW(exe, 0, static_cast<DWORD>(bytes.size()), bytes.data()) ||
        !VerQueryValueW(bytes.data(), L"\\", reinterpret_cast<void**>(&info), &size) ||
        size < sizeof(*info))
        throw std::runtime_error("Cannot identify AE version.");
    return std::to_string(HIWORD(info->dwFileVersionMS)) + "." +
           std::to_string(LOWORD(info->dwFileVersionMS)) + "." +
           std::to_string(HIWORD(info->dwFileVersionLS));
}

HANDLE createPipe(const std::wstring& path) {
    // Restrict the kernel object to the user running this AE process.
    HANDLE token{};
    if (!OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token))
        throw std::runtime_error("No process token.");
    alignas(TOKEN_USER) BYTE user[sizeof(TOKEN_USER) + SECURITY_MAX_SID_SIZE];
    DWORD used{};
    BOOL ok = GetTokenInformation(token, TokenUser, user, sizeof(user), &used);
    CloseHandle(token);
    LPWSTR sid{};
    if (!ok || !ConvertSidToStringSidW(reinterpret_cast<TOKEN_USER*>(user)->User.Sid, &sid))
        throw std::runtime_error("No user SID.");
    std::wstring dacl = std::wstring(L"D:P(A;;GA;;;") + sid + L")";
    LocalFree(sid);
    PSECURITY_DESCRIPTOR descriptor{};
    if (!ConvertStringSecurityDescriptorToSecurityDescriptorW(dacl.c_str(),
            SDDL_REVISION_1, &descriptor, nullptr))
        throw std::runtime_error("Cannot protect AE pipe.");
    SECURITY_ATTRIBUTES security{sizeof(SECURITY_ATTRIBUTES), descriptor, FALSE};
    HANDLE pipe = CreateNamedPipeW(path.c_str(), PIPE_ACCESS_DUPLEX | FILE_FLAG_FIRST_PIPE_INSTANCE,
        PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_NOWAIT | PIPE_REJECT_REMOTE_CLIENTS,
        1, 512 * 1024, 256 * 1024, 0, &security);
    LocalFree(descriptor);
    if (pipe == INVALID_HANDLE_VALUE) throw std::runtime_error("Cannot create AE pipe.");
    return pipe;
}

class Pipe final : public Endpoint {
    HANDLE handle;
public:
    Pipe() {
        session = sessionName(GetCurrentProcessId(), appVersion());
        handle = createPipe(L"\\\\.\\pipe\\Yueli.AEMCP.1." + std::wstring(session.begin(), session.end()));
    }
    ~Pipe() override { CloseHandle(handle); }

    bool acceptClient() override {
        if (ConnectNamedPipe(handle, nullptr)) return connected();
        DWORD error = GetLastError();
        if (error == ERROR_NO_DATA) closeClient();
        return error == ERROR_PIPE_CONNECTED;
    }
    bool connected() override {
        DWORD available{};
        return PeekNamedPipe(handle, nullptr, 0, nullptr, &available, nullptr) != FALSE;
    }
    int receive(char* buffer, int size) override {
        DWORD n{};
        if (ReadFile(handle, buffer, size, &n, nullptr)) return static_cast<int>(n);
        return GetLastError() == ERROR_NO_DATA && connected() ? 0 : -1;
    }
    int send(const char* buffer, int size) override {
        DWORD n{};
        if (WriteFile(handle, buffer, size, &n, nullptr)) return static_cast<int>(n);
        return GetLastError() == ERROR_NO_DATA && connected() ? 0 : -1;
    }
    void closeClient() override { DisconnectNamedPipe(handle); }
};
} // namespace

std::unique_ptr<Endpoint> listenLocal() { return std::make_unique<Pipe>(); }
} // namespace aemcp
