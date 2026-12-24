# Concise CMake sample for the bundled samples Dir.
cmake_minimum_required(VERSION 3.16)
project(trich_samples LANGUAGES C)

set(CMAKE_C_STANDARD 11)
set(CMAKE_C_STANDARD_REQUIRED ON)

option(TRICH_SAMPLES_TESTS "Build sample tests" ON)

add_library(sample_core STATIC sample.c)
target_compile_options(sample_core PRIVATE -Wall -Wextra)
target_include_directories(sample_core PUBLIC ${CMAKE_CURRENT_SOURCE_DIR})

add_executable(sample_main sample.c)
target_link_libraries(sample_main PRIVATE sample_core)
target_compile_definitions(sample_main PRIVATE TRICH_SAMPLE_MAIN=1)

if(TRICH_SAMPLES_TESTS)
  enable_testing()
  add_test(NAME sample_runs COMMAND sample_main)
  set_tests_properties(sample_runs PROPERTIES TIMEOUT 10)
endif()

foreach(target IN LISTS CMAKE_BUILD_TYPE)
  message(STATUS "Build type: ${target}")
endforeach()
