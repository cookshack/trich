#define _POSIX_C_SOURCE 200809L

#include "protocol.h"
#include "scenario.h"

#include <stdio.h>
#include <string.h>

/* ------------------------------------------------------------------------- */
/* CLI */

static void usage(FILE *out, const char *argv0)
{
  fprintf(out,
          "usage: %s run <scenario.scn> [--work DIR] [--state PATH] "
          "[--frame PATH] [--trace PATH]\n"
          "       %s --protocol stdio [--work DIR]\n"
          "       %s --help\n"
          "\n"
          "Runs a trich v0 event scenario headlessly. Fixture files are\n"
          "written into --work (or a temporary workspace), events feed the\n"
          "slice core, and canonical .state/.frame/.trace files are emitted.\n"
          "Outputs default to ./<scenario-name>.{state,frame,trace}.\n"
          "\n"
          "--protocol stdio serves line-delimited JSON requests on stdin and\n"
          "one JSON response per line on stdout until EOF. --work sets the\n"
          "workspace root; without it a temporary workspace is removed on exit.\n",
          argv0, argv0, argv0);
}

static int protocol_main(int argc, char **argv)
{
  const char *work_arg = NULL;
  int i;

  if (argc < 3) {
    fprintf(stderr, "trich-slice: --protocol needs a transport\n");
    usage(stderr, argv[0]);
    return 2;
  }
  if (strcmp(argv[2], "stdio") != 0) {
    fprintf(stderr, "trich-slice: unknown protocol transport: %s\n", argv[2]);
    usage(stderr, argv[0]);
    return 2;
  }
  for (i = 3; i < argc; i++) {
    if (strcmp(argv[i], "--work") == 0 && i + 1 < argc)
      work_arg = argv[++i];
    else if (argv[i][0] == '-') {
      fprintf(stderr, "trich-slice: unknown or incomplete option: %s\n",
              argv[i]);
      usage(stderr, argv[0]);
      return 2;
    }
    else {
      fprintf(stderr, "trich-slice: unexpected argument: %s\n", argv[i]);
      return 2;
    }
  }
  return slice_protocol_run(work_arg);
}

int main(int argc, char **argv)
{
  SliceScenarioOptions opt;
  int i;
  int have_scenario = 0;

  memset(&opt, 0, sizeof(opt));
  if (argc < 2 || strcmp(argv[1], "--help") == 0 ||
      strcmp(argv[1], "-h") == 0) {
    usage(argc < 2 ? stderr : stdout, argv[0]);
    return argc < 2 ? 2 : 0;
  }
  if (strcmp(argv[1], "--protocol") == 0)
    return protocol_main(argc, argv);
  if (strcmp(argv[1], "run") != 0) {
    fprintf(stderr, "trich-slice: unknown command: %s\n", argv[1]);
    usage(stderr, argv[0]);
    return 2;
  }
  opt.emit_defaults = 1;
  for (i = 2; i < argc; i++) {
    if (strcmp(argv[i], "--work") == 0 && i + 1 < argc)
      opt.work_arg = argv[++i];
    else if (strcmp(argv[i], "--state") == 0 && i + 1 < argc)
      opt.state_arg = argv[++i];
    else if (strcmp(argv[i], "--frame") == 0 && i + 1 < argc)
      opt.frame_arg = argv[++i];
    else if (strcmp(argv[i], "--trace") == 0 && i + 1 < argc)
      opt.trace_arg = argv[++i];
    else if (argv[i][0] == '-') {
      fprintf(stderr, "trich-slice: unknown or incomplete option: %s\n",
              argv[i]);
      usage(stderr, argv[0]);
      return 2;
    }
    else if (!have_scenario) {
      opt.scenario_path = argv[i];
      have_scenario = 1;
    }
    else {
      fprintf(stderr, "trich-slice: unexpected argument: %s\n", argv[i]);
      return 2;
    }
  }
  if (!have_scenario) {
    fprintf(stderr, "trich-slice: run needs a scenario file\n");
    usage(stderr, argv[0]);
    return 2;
  }
  return slice_scenario_run(&opt);
}
