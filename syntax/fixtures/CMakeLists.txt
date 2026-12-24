# Small production CMake fixture.
#[[ Bracket comment with version 1.0 ]]
cmake_minimum_required(VERSION 3.20)
project(trich_syntax LANGUAGES C)

set(CMAKE_C_STANDARD 11)
set(TRICH_VERSION 1.2)
option(TRICH_ENABLE_TESTS "Build tests" ON)

if(TRICH_ENABLE_TESTS)
  add_executable(syntax_test main.c)
  target_link_libraries(syntax_test PRIVATE pthread)
  message(STATUS [[bracket argument: ${TRICH_VERSION}]])
endif()

foreach(name alpha beta)
  message(STATUS "target: ${name}")
endforeach()
