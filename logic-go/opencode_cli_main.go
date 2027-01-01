package logic

import (
	"fmt"
	"os"
	"strings"
)

func ocMainWrapper(argv []string) int {
	args := []string{}
	if len(argv) > 1 {
		args = argv[1:]
	}
	command := ""
	if len(args) == 0 {
		return ocHandleTopError(ocNewErr("missing command (run, ensure, resume, candidates, prune, status, stop, stop-all, logs, buffer; see --help)", 2))
	}
	if args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(ocStdout, ocUsage())
		return 0
	}
	if args[0] == "buffer" {
		args = args[1:]
		if len(args) == 0 {
			return ocHandleTopError(ocNewErr("missing buffer subcommand (ensure, start, up, resume, candidates, prune, status, stop, logs; see --help)", 2))
		}
		if args[0] == "--help" || args[0] == "-h" {
			fmt.Fprint(ocStdout, ocUsage())
			return 0
		}
		allowed := map[string]bool{
			"ensure": true, "start": true, "up": true, "resume": true, "restart": true,
			"candidates": true, "prune": true, "status": true, "stop": true, "logs": true,
		}
		if !allowed[args[0]] {
			return ocHandleTopError(ocNewErr("unknown buffer subcommand: "+args[0]+" (see --help)", 2))
		}
		command = args[0]
		args = args[1:]
	} else {
		allowed := map[string]bool{
			"run": true, "ensure": true, "start": true, "up": true, "resume": true,
			"restart": true, "candidates": true, "prune": true, "status": true,
			"stop": true, "stop-all": true, "logs": true,
		}
		if !allowed[args[0]] {
			return ocHandleTopError(ocNewErr("unknown command: "+args[0]+" (see --help)", 2))
		}
		command = args[0]
		args = args[1:]
	}
	switch command {
	case "run", "ensure", "start", "up", "resume", "restart":
		mode := command
		if command == "start" || command == "up" {
			mode = "ensure"
		}
		opts, err := ocParseContainerArgs(args, mode)
		if err != nil {
			if ce, ok := err.(*ocCliError); ok && ce.message == "HELP" {
				fmt.Fprint(ocStdout, ocUsage())
				return 0
			}
			return ocHandleTopError(err)
		}
		switch command {
		case "run":
			return ocRunCmd(opts)
		case "ensure", "start", "up":
			return ocEnsureCmd(opts)
		case "resume":
			return ocResumeCmd(opts)
		case "restart":
			return ocRestartCmd(opts)
		}
	case "candidates":
		opts, err := ocParseCandidatesArgs(args)
		if err != nil {
			return ocHandleTopError(err)
		}
		if opts.help {
			fmt.Fprint(ocStdout, ocUsage())
			return 0
		}
		return ocCandidatesCmd(opts)
	case "prune":
		opts, err := ocParsePruneArgs(args)
		if err != nil {
			return ocHandleTopError(err)
		}
		if opts.help {
			fmt.Fprint(ocStdout, ocUsage())
			return 0
		}
		return ocPruneCmd(opts)
	case "status", "stop", "stop-all", "logs":
		opts, err := ocParseLookupArgs(args, command)
		if err != nil {
			return ocHandleTopError(err)
		}
		if opts.help {
			fmt.Fprint(ocStdout, ocUsage())
			return 0
		}
		switch command {
		case "status":
			return ocStatusCmd(opts)
		case "stop":
			return ocStopCmd(opts)
		case "stop-all":
			return ocStopAllCmd(opts)
		case "logs":
			return ocLogsCmd(opts)
		}
	}
	return ocHandleTopError(ocNewErr("unknown command: "+strings.Join(args, " "), 2))
}

// TrichOpencodeMain is the exported CLI entry point for cmd/trich-opencode.
func TrichOpencodeMain(argv []string) int {
	ocResetState()
	ocStdout = os.Stdout
	ocStderr = os.Stderr
	if wd, err := os.Getwd(); err == nil {
		ocCwd = wd
	} else {
		ocCwd = "/"
	}
	return ocMainWrapper(argv)
}

// TrichOpencodeMainWithIO is used by tests to capture output and current dir.
func TrichOpencodeMainWithIO(argv []string, stdout, stderr interface{ Write([]byte) (int, error) }, cwd string) int {
	oldOut, oldErr, oldCwd := ocStdout, ocStderr, ocCwd
	defer func() {
		ocStdout, ocStderr, ocCwd = oldOut, oldErr, oldCwd
	}()
	ocResetState()
	ocStdout = stdout
	ocStderr = stderr
	ocCwd = cwd
	return ocMainWrapper(argv)
}
