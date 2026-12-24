package logic

import (
	"bufio"
	"fmt"
	"os"
)

func writeResponseLine(b []byte) {
	b = append(b, '\n')
	_, _ = os.Stdout.Write(b)
}

func sendOK() {
	_, _ = os.Stdout.Write([]byte("{\"ok\":true}\n"))
}

func sendError(message string) {
	var b []byte
	b = append(b, []byte("{\"ok\":false,\"error\":")...)
	b = jsonStringBytes(b, message)
	b = append(b, '}')
	writeResponseLine(b)
}

func sendState(core *SliceCore) {
	state := buildState(core)
	frame := buildFrame(core)
	stateText := sxAstToText(state)
	frameText := sxAstToText(frame)
	var b []byte
	b = append(b, []byte("{\"ok\":true,\"state\":")...)
	b = jsonStringBytes(b, stateText)
	b = append(b, []byte(",\"frame\":")...)
	b = jsonStringBytes(b, frameText)
	b = append(b, '}')
	writeResponseLine(b)
}

func applyEventNode(core *SliceCore, node *SxNode) {
	ev, evErr := eventFromNode(node)
	if evErr != "" {
		sendError(evErr)
		return
	}
	var res SliceResult
	if !sliceApply(core, ev, &res) {
		msg := res.Error
		if msg == "" {
			msg = "event failed"
		}
		sendError(msg)
	} else {
		sendOK()
	}
}

func handleRequest(core *SliceCore, req *JsonVal) {
	op := jsonGet(req, "op")
	if op == nil {
		sendError("missing op")
		return
	}
	if op.Kind != JSONString {
		sendError("op must be a string")
		return
	}
	switch op.Str {
	case "open":
		path := jsonGet(req, "path")
		if path == nil || path.Kind != JSONString {
			sendError("open needs a string path")
			return
		}
		node := sxList()
		sxAddAtom(node, "open")
		sxAddString(node, path.Str)
		applyEventNode(core, node)
	case "apply":
		event := jsonGet(req, "event")
		if event == nil {
			sendError("apply needs event")
			return
		}
		node, errMsg := eventNodeFromJSON(event)
		if node == nil {
			if errMsg == "" {
				errMsg = "invalid event"
			}
			sendError(errMsg)
			return
		}
		applyEventNode(core, node)
	case "save":
		path := jsonGet(req, "path")
		if path != nil && path.Kind != JSONString {
			sendError("save path must be a string")
			return
		}
		node := sxList()
		sxAddAtom(node, "save")
		if path != nil {
			sxAddString(node, path.Str)
		}
		applyEventNode(core, node)
	case "state":
		sendState(core)
	default:
		msg := fmt.Sprintf("unknown op: %s", op.Str)
		sendError(TruncBytes(msg, 159))
	}
}

func handleLine(core *SliceCore, line string) {
	req, parseErr := jsonParseText(line)
	if req == nil {
		msg := parseErr
		if msg == "" {
			msg = "invalid json"
		}
		sendError(TruncBytes(msg, 255))
		return
	}
	if req.Kind != JSONObject {
		sendError("request must be a JSON object")
		return
	}
	handleRequest(core, req)
}

func ProtocolRun(workArg *string) int {
	work, tempWork, err := workInit(workArg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trich-slice: cannot create temp workspace: %s\n",
			StrerrorLike(err))
		return 2
	}
	defer workCleanup(work, tempWork)
	core := sliceNew(work)
	reader := bufio.NewReader(os.Stdin)
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
				line = line[:len(line)-1]
			}
			handleLine(core, line)
		}
		if readErr != nil {
			break
		}
	}
	return 0
}
