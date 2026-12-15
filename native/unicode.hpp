#pragma once

#include <string>
#include <vector>

namespace aemcp {
using Text = std::vector<unsigned short>;
Text utf16(const std::string& s);
std::string utf8(const unsigned short* s);
std::string effectLabel(const char* s);
} // namespace aemcp
