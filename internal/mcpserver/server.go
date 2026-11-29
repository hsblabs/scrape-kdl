package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const serverInstructions = "Use get_catalog to inspect the closed-world Scraping KDL built-ins, types, and keywords; inspect_html and probe_selector to explore HTML fixtures with scrape-kdl's portable CSS selector engine; and verify_extractor to validate and test candidate .kdl specifications offline without network or browser activity."

// Options configures an MCP stdio server.
type Options struct {
	Version         string
	RootDir         string
	MaxFileBytes    int64
	MaxMessageBytes int64
}

// Server handles MCP JSON-RPC 2.0 requests over stdio.
type Server struct {
	version         string
	files           *fileAccess
	maxMessageBytes int64
	protocolVersion string
}

// New constructs a Server. Callers must call Close when done.
func New(opts Options) (*Server, error) {
	files, err := newFileAccess(opts.RootDir, opts.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	version := opts.Version
	if version == "" {
		version = "dev"
	}
	maxMsg := opts.MaxMessageBytes
	if maxMsg <= 0 {
		maxMsg = DefaultMaxMessageBytes
	}
	return &Server{
		version:         version,
		files:           files,
		maxMessageBytes: maxMsg,
		protocolVersion: defaultProtocolVersion,
	}, nil
}

// Close releases any underlying root directory handle.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	return s.files.Close()
}

// Serve runs the newline-delimited JSON-RPC 2.0 loop until EOF on stdin,
// context cancellation, or a transport write error.
func (s *Server) Serve(ctx context.Context, stdin io.Reader, stdout io.Writer) error {
	reader := bufio.NewReader(stdin)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, tooLarge, err := readBoundedLine(reader, s.maxMessageBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(bytes.TrimSpace(line)) == 0 {
					return nil
				}
				// Process final unterminated message before returning EOF.
			} else {
				return err
			}
		}
		if tooLarge {
			resp := jsonRPCResponse{
				JSONRPC: jsonRPCVersion,
				ID:      json.RawMessage("null"),
				Error: &jsonRPCError{
					Code:    codeInvalidRequest,
					Message: fmt.Sprintf("message exceeds maximum size of %d bytes", s.maxMessageBytes),
				},
			}
			if writeErr := writeResponse(stdout, resp); writeErr != nil {
				return writeErr
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			if errors.Is(err, io.EOF) {
				return nil
			}
			continue
		}

		resp, shouldRespond := s.HandleMessage(ctx, trimmed)
		if shouldRespond {
			if writeErr := writeResponse(stdout, resp); writeErr != nil {
				return writeErr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

// HandleMessage processes one raw JSON-RPC 2.0 message and returns the
// response envelope plus a boolean indicating whether a response should be
// sent (false for notifications).
func (s *Server) HandleMessage(ctx context.Context, raw []byte) (jsonRPCResponse, bool) {
	var req jsonRPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return jsonRPCResponse{
			JSONRPC: jsonRPCVersion,
			ID:      json.RawMessage("null"),
			Error: &jsonRPCError{
				Code:    codeParseError,
				Message: fmt.Sprintf("parse error: %v", err),
			},
		}, true
	}

	isNotification := len(bytes.TrimSpace(req.ID)) == 0
	if req.JSONRPC != jsonRPCVersion || req.Method == "" {
		if isNotification {
			return jsonRPCResponse{}, false
		}
		return errorResponse(req.ID, codeInvalidRequest, "invalid JSON-RPC 2.0 request"), true
	}

	switch req.Method {
	case "initialize":
		var params initializeParams
		if len(bytes.TrimSpace(req.Params)) > 0 {
			if err := json.Unmarshal(req.Params, &params); err != nil {
				if isNotification {
					return jsonRPCResponse{}, false
				}
				return errorResponse(req.ID, codeInvalidParams, fmt.Sprintf("invalid initialize params: %v", err)), true
			}
		}
		s.protocolVersion = negotiateProtocolVersion(params.ProtocolVersion)
		if isNotification {
			return jsonRPCResponse{}, false
		}
		return jsonRPCResponse{
			JSONRPC: jsonRPCVersion,
			ID:      req.ID,
			Result: initializeResult{
				ProtocolVersion: s.protocolVersion,
				Capabilities: serverCapabilities{
					Tools: &toolsCapability{ListChanged: false},
				},
				ServerInfo: implementationInfo{
					Name:    "scrape-kdl",
					Version: s.version,
				},
				Instructions: serverInstructions,
			},
		}, true

	case "notifications/initialized", "notifications/cancelled":
		return jsonRPCResponse{}, false

	case "ping":
		if isNotification {
			return jsonRPCResponse{}, false
		}
		return jsonRPCResponse{
			JSONRPC: jsonRPCVersion,
			ID:      req.ID,
			Result:  map[string]any{},
		}, true

	case "tools/list":
		if isNotification {
			return jsonRPCResponse{}, false
		}
		return jsonRPCResponse{
			JSONRPC: jsonRPCVersion,
			ID:      req.ID,
			Result:  listToolsResult{Tools: toolDefinitions()},
		}, true

	case "tools/call":
		var params callToolParams
		if err := decodeStrictArgs(req.Params, &params); err != nil {
			if isNotification {
				return jsonRPCResponse{}, false
			}
			return errorResponse(req.ID, codeInvalidParams, fmt.Sprintf("invalid tools/call params: %v", err)), true
		}
		if params.Name == "" {
			if isNotification {
				return jsonRPCResponse{}, false
			}
			return errorResponse(req.ID, codeInvalidParams, "tools/call requires a non-empty tool name"), true
		}
		result, rpcErr := s.callTool(ctx, params.Name, params.Arguments)
		if isNotification {
			return jsonRPCResponse{}, false
		}
		if rpcErr != nil {
			return jsonRPCResponse{
				JSONRPC: jsonRPCVersion,
				ID:      req.ID,
				Error:   rpcErr,
			}, true
		}
		return jsonRPCResponse{
			JSONRPC: jsonRPCVersion,
			ID:      req.ID,
			Result:  result,
		}, true

	default:
		if isNotification {
			return jsonRPCResponse{}, false
		}
		return errorResponse(req.ID, codeMethodNotFound, fmt.Sprintf("method not found: %s", req.Method)), true
	}
}

func errorResponse(id json.RawMessage, code int, message string) jsonRPCResponse {
	if len(bytes.TrimSpace(id)) == 0 {
		id = json.RawMessage("null")
	}
	return jsonRPCResponse{
		JSONRPC: jsonRPCVersion,
		ID:      id,
		Error: &jsonRPCError{
			Code:    code,
			Message: message,
		},
	}
}

func writeResponse(stdout io.Writer, resp jsonRPCResponse) error {
	data, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("marshal JSON-RPC response: %w", err)
	}
	data = append(data, '\n')
	_, err = stdout.Write(data)
	return err
}

func readBoundedLine(reader *bufio.Reader, maxBytes int64) ([]byte, bool, error) {
	var buf bytes.Buffer
	tooLarge := false
	for {
		chunk, err := reader.ReadSlice('\n')
		if !tooLarge {
			if int64(buf.Len()+len(chunk)) > maxBytes {
				tooLarge = true
				buf.Reset()
			} else {
				buf.Write(chunk)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			return buf.Bytes(), tooLarge, err
		}
		return buf.Bytes(), tooLarge, nil
	}
}
