cmake_minimum_required(VERSION 3.24)
project(YueliAEMCP VERSION 0.6.0 LANGUAGES CXX)

set(AE_SDK "$ENV{AE_SDK}" CACHE PATH "After Effects SDK Examples directory")
if(NOT EXISTS "${AE_SDK}/Headers/AE_GeneralPlug.h")
  message(FATAL_ERROR "Set AE_SDK to the Adobe SDK Examples directory (Headers, Resources, Util).")
endif()

# One pinned, header-only dependency. The build directory doubles as the download cache.
set(json_header "${CMAKE_CURRENT_BINARY_DIR}/third_party/nlohmann/json.hpp")
file(DOWNLOAD
  "https://raw.githubusercontent.com/nlohmann/json/v3.12.0/single_include/nlohmann/json.hpp"
  "${json_header}" TLS_VERIFY ON
  EXPECTED_HASH SHA256=aaf127c04cb31c406e5b04a63f1ae89369fccde6d8fa7cdda1ed4f32dfc5de63)

add_library(YueliAEMCP MODULE entry.cpp channel.cpp host.cpp layers.cpp preview.cpp pick.cpp dependencies.cpp impact.cpp effects.cpp observation.cpp write.cpp)
target_compile_features(YueliAEMCP PRIVATE cxx_std_17)
target_include_directories(YueliAEMCP SYSTEM PRIVATE
  "${AE_SDK}/Headers" "${AE_SDK}/Headers/SP" "${AE_SDK}/Util"
  "${AE_SDK}/Resources" "${CMAKE_CURRENT_BINARY_DIR}/third_party")
target_compile_definitions(YueliAEMCP PRIVATE YUELI_VERSION="${PROJECT_VERSION}")
set_target_properties(YueliAEMCP PROPERTIES PREFIX "")

set(pipl "${CMAKE_CURRENT_SOURCE_DIR}/Plugin.r")
if(WIN32 AND MSVC AND CMAKE_SIZEOF_VOID_P EQUAL 8)
  enable_language(RC)
  set(rc "${CMAKE_CURRENT_BINARY_DIR}/Plugin.rc")
  add_custom_command(OUTPUT "${rc}"
    COMMAND "${CMAKE_CXX_COMPILER}" /nologo /I "${AE_SDK}/Headers" /P /EP /FiPlugin.rr /Tc${pipl}
    COMMAND "${AE_SDK}/Resources/PiPLtool.exe" Plugin.rr Plugin.rrc
    COMMAND "${CMAKE_CXX_COMPILER}" /nologo /DMSWindows /P /EP /FiPlugin.rc /TcPlugin.rrc
    DEPENDS "${pipl}" "${AE_SDK}/Resources/PiPLtool.exe"
    VERBATIM)
  target_sources(YueliAEMCP PRIVATE windows.cpp "${rc}")
  target_compile_definitions(YueliAEMCP PRIVATE MSWindows NOMINMAX WIN32_LEAN_AND_MEAN)
  target_compile_options(YueliAEMCP PRIVATE "$<$<COMPILE_LANGUAGE:CXX>:/utf-8;/permissive-;/W4>")
  target_link_libraries(YueliAEMCP PRIVATE advapi32 version)
  set_target_properties(YueliAEMCP PROPERTIES SUFFIX ".aex"
    MSVC_RUNTIME_LIBRARY "MultiThreaded$<$<CONFIG:Debug>:Debug>")
elseif(APPLE)
  find_library(CORE_FOUNDATION CoreFoundation REQUIRED)
  find_library(CARBON Carbon REQUIRED)
  set(resource "${CMAKE_CURRENT_BINARY_DIR}/YueliAEMCP.rsrc")
  add_custom_command(OUTPUT "${resource}"
    COMMAND xcrun Rez -d __x86_64__=1 -i "${AE_SDK}/Headers" -i "${AE_SDK}/Resources"
            -useDF -o "${resource}" "${pipl}"
    DEPENDS "${pipl}" "${AE_SDK}/Resources/AE_General.r" VERBATIM)
  set_source_files_properties("${resource}" PROPERTIES MACOSX_PACKAGE_LOCATION Resources)
  target_sources(YueliAEMCP PRIVATE macos.cpp "${resource}")
  target_link_libraries(YueliAEMCP PRIVATE "${CORE_FOUNDATION}" "${CARBON}")
  target_compile_options(YueliAEMCP PRIVATE -Wall -Wextra)
  set_target_properties(YueliAEMCP PROPERTIES BUNDLE TRUE BUNDLE_EXTENSION plugin)
  configure_file(Info.plist.in "${CMAKE_CURRENT_BINARY_DIR}/Info.plist")
  add_custom_command(TARGET YueliAEMCP POST_BUILD
    COMMAND "${CMAKE_COMMAND}" -E copy "${CMAKE_CURRENT_BINARY_DIR}/Info.plist"
      "$<TARGET_BUNDLE_DIR:YueliAEMCP>/Contents/Info.plist" VERBATIM)
else()
  message(FATAL_ERROR "Build with Windows x64 MSVC or macOS Xcode.")
endif()
install(TARGETS YueliAEMCP LIBRARY DESTINATION . BUNDLE DESTINATION .)
