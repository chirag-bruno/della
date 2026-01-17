// Command generate parses gRPC service definitions and generates:
// 1. Go bridge code (app_gen.go) that exposes all gRPC methods to Wails
// 2. TypeScript types and hooks for the frontend
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
)

// Service represents a gRPC service
type Service struct {
	Name       string
	ClientName string // e.g., "Root", "Collections"
	Methods    []Method
}

// Method represents a gRPC method
type Method struct {
	Name         string
	Service      string
	ClientName   string
	RequestType  string
	ResponseType string
	EventType    string // For streaming methods, the event type
	IsStreaming  bool
	Comment      string
}

// Field represents a protobuf message field
type Field struct {
	Name     string
	Type     string
	JSONName string
	Optional bool
	IsArray  bool
}

// Message represents a protobuf message
type Message struct {
	Name   string
	Fields []Field
}

func main() {
	// Find the dellad module path
	delladPath := os.Getenv("DELLAD_PATH")
	if delladPath == "" {
		fmt.Println("DELLAD_PATH not set, please set it to the dellad module path")
		os.Exit(1)
	}

	protoDir := filepath.Join(delladPath, "gen", "proto", "v1")

	// Parse all *_grpc.pb.go files
	services, err := parseGRPCFiles(protoDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing gRPC files: %v\n", err)
		os.Exit(1)
	}

	// Parse all *.pb.go files for message types
	messages, err := parseMessageFiles(protoDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing message files: %v\n", err)
		os.Exit(1)
	}

	// Collect unary and streaming methods separately
	var unaryMethods []Method
	var streamingMethods []Method
	for _, svc := range services {
		for _, m := range svc.Methods {
			if m.IsStreaming {
				streamingMethods = append(streamingMethods, m)
			} else {
				unaryMethods = append(unaryMethods, m)
			}
		}
	}

	// Sort methods by name
	sort.Slice(unaryMethods, func(i, j int) bool {
		return unaryMethods[i].Name < unaryMethods[j].Name
	})
	sort.Slice(streamingMethods, func(i, j int) bool {
		return streamingMethods[i].Name < streamingMethods[j].Name
	})

	// Collect all message types used in methods
	usedMessages := make(map[string]bool)
	for _, m := range unaryMethods {
		usedMessages[m.RequestType] = true
		usedMessages[m.ResponseType] = true
	}
	for _, m := range streamingMethods {
		usedMessages[m.RequestType] = true
		usedMessages[m.EventType] = true
	}

	// Generate Go bridge code
	if err := generateGoBridge(unaryMethods, streamingMethods); err != nil {
		fmt.Fprintf(os.Stderr, "Error generating Go bridge: %v\n", err)
		os.Exit(1)
	}

	// Generate TypeScript types and hooks
	if err := generateTypeScript(unaryMethods, streamingMethods, messages, usedMessages); err != nil {
		fmt.Fprintf(os.Stderr, "Error generating TypeScript: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("Generation complete!")
	fmt.Printf("  - %d unary procedures\n", len(unaryMethods))
	fmt.Printf("  - %d streaming procedures\n", len(streamingMethods))
}

func parseGRPCFiles(dir string) ([]Service, error) {
	var services []Service

	files, err := filepath.Glob(filepath.Join(dir, "*_grpc.pb.go"))
	if err != nil {
		return nil, err
	}

	for _, file := range files {
		fileServices, err := parseGRPCFile(file)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", file, err)
		}
		services = append(services, fileServices...)
	}

	return services, nil
}

func parseGRPCFile(filename string) ([]Service, error) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, filename, nil, parser.ParseComments)
	if err != nil {
		return nil, err
	}

	var services []Service

	// Find all *ServiceClient interfaces
	for _, decl := range node.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok || genDecl.Tok != token.TYPE {
			continue
		}

		for _, spec := range genDecl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}

			name := typeSpec.Name.Name
			if !strings.HasSuffix(name, "ServiceClient") {
				continue
			}

			interfaceType, ok := typeSpec.Type.(*ast.InterfaceType)
			if !ok {
				continue
			}

			serviceName := strings.TrimSuffix(name, "Client")
			clientName := strings.TrimSuffix(serviceName, "Service")

			service := Service{
				Name:       serviceName,
				ClientName: clientName,
			}

			for _, method := range interfaceType.Methods.List {
				if len(method.Names) == 0 {
					continue
				}

				funcType, ok := method.Type.(*ast.FuncType)
				if !ok {
					continue
				}

				methodName := method.Names[0].Name
				m := Method{
					Name:       methodName,
					Service:    serviceName,
					ClientName: clientName,
				}

				// Extract request type from second parameter
				if funcType.Params != nil && len(funcType.Params.List) >= 2 {
					if starExpr, ok := funcType.Params.List[1].Type.(*ast.StarExpr); ok {
						if ident, ok := starExpr.X.(*ast.Ident); ok {
							m.RequestType = ident.Name
						}
					}
				}

				// Extract response/event type from first result
				if funcType.Results != nil && len(funcType.Results.List) >= 1 {
					result := funcType.Results.List[0]

					// Check if it's a streaming response: grpc.ServerStreamingClient[EventType]
					if indexExpr, ok := result.Type.(*ast.IndexExpr); ok {
						m.IsStreaming = true
						// Extract the event type from the generic parameter
						if ident, ok := indexExpr.Index.(*ast.Ident); ok {
							m.EventType = ident.Name
						}
					} else if starExpr, ok := result.Type.(*ast.StarExpr); ok {
						if ident, ok := starExpr.X.(*ast.Ident); ok {
							m.ResponseType = ident.Name
						}
					}
				}

				if method.Doc != nil {
					m.Comment = strings.TrimSpace(method.Doc.Text())
				}

				// Include both unary and streaming methods
				if m.RequestType != "" && (m.ResponseType != "" || m.EventType != "") {
					service.Methods = append(service.Methods, m)
				}
			}

			if len(service.Methods) > 0 {
				services = append(services, service)
			}
		}
	}

	return services, nil
}

func parseMessageFiles(dir string) ([]Message, error) {
	var messages []Message

	files, err := filepath.Glob(filepath.Join(dir, "*.pb.go"))
	if err != nil {
		return nil, err
	}

	for _, file := range files {
		if strings.HasSuffix(file, "_grpc.pb.go") {
			continue
		}

		fileMessages, err := parseMessageFile(file)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", file, err)
		}
		messages = append(messages, fileMessages...)
	}

	return messages, nil
}

func parseMessageFile(filename string) ([]Message, error) {
	content, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}

	var messages []Message
	contentStr := string(content)

	// Match struct definitions
	structRegex := regexp.MustCompile(`(?s)type (\w+) struct \{([^}]+)\}`)
	fieldRegex := regexp.MustCompile(`(\w+)\s+(\S+)\s+` + "`" + `protobuf:"[^"]*name=(\w+)[^"]*"[^` + "`" + `]*json:"([^"]*)"`)

	// Match oneof getter methods: func (x *Type) GetField() *FieldType
	oneofGetterRegex := regexp.MustCompile(`func \(x \*(\w+)\) Get(\w+)\(\) \*(\w+) \{`)

	matches := structRegex.FindAllStringSubmatch(contentStr, -1)
	for _, match := range matches {
		typeName := match[1]
		structBody := match[2]

		// Skip internal protobuf types
		if strings.HasPrefix(typeName, "file_") || strings.Contains(typeName, "protoimpl") {
			continue
		}

		msg := Message{Name: typeName}

		fieldMatches := fieldRegex.FindAllStringSubmatch(structBody, -1)
		for _, fm := range fieldMatches {
			if len(fm) < 5 {
				continue
			}
			fieldName := fm[1]
			fieldType := fm[2]
			jsonName := fm[4]

			// Skip internal fields
			if strings.HasPrefix(fieldName, "state") ||
				strings.HasPrefix(fieldName, "unknownFields") ||
				strings.HasPrefix(fieldName, "sizeCache") ||
				strings.Contains(fieldType, "oneof") {
				continue
			}

			// Clean up json name
			jsonName = strings.Split(jsonName, ",")[0]

			isArray := strings.HasPrefix(fieldType, "[]")
			tsType := goTypeToTS(fieldType)

			field := Field{
				Name:     fieldName,
				Type:     tsType,
				JSONName: jsonName,
				Optional: strings.Contains(fm[4], "omitempty"),
				IsArray:  isArray,
			}
			msg.Fields = append(msg.Fields, field)
		}

		// Check for oneof fields by looking for getter methods
		oneofMatches := oneofGetterRegex.FindAllStringSubmatch(contentStr, -1)
		for _, om := range oneofMatches {
			if len(om) < 4 {
				continue
			}
			structName := om[1]
			fieldName := om[2]
			fieldType := om[3]

			// Only add to the matching struct
			if structName != typeName {
				continue
			}

			// Skip internal getters (Event, etc.)
			if fieldName == "Event" {
				continue
			}

			// Convert to lowercase for JSON name
			jsonName := strings.ToLower(fieldName[:1]) + fieldName[1:]

			field := Field{
				Name:     fieldName,
				Type:     fieldType,
				JSONName: jsonName,
				Optional: true,
				IsArray:  false,
			}
			msg.Fields = append(msg.Fields, field)
		}

		messages = append(messages, msg)
	}

	return messages, nil
}

func goTypeToTS(goType string) string {
	isArray := strings.HasPrefix(goType, "[]")
	goType = strings.TrimPrefix(goType, "[]")
	goType = strings.TrimPrefix(goType, "*")

	var tsType string
	switch goType {
	case "string":
		tsType = "string"
	case "int32", "int64", "uint32", "uint64", "float32", "float64":
		tsType = "number"
	case "bool":
		tsType = "boolean"
	default:
		tsType = goType
	}

	if isArray {
		return tsType + "[]"
	}
	return tsType
}

func generateGoBridge(unaryMethods []Method, streamingMethods []Method) error {
	tmpl := `// Code generated by cmd/generate. DO NOT EDIT.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	v1 "github.com/chirag-bruno/dellad/gen/proto/v1"
)

// Procedure represents a gRPC procedure that can be called
type Procedure string

const (
{{- range .UnaryMethods }}
	Procedure{{ .Name }} Procedure = "{{ .Name }}"
{{- end }}
)

// StreamProcedure represents a streaming gRPC procedure
type StreamProcedure string

const (
{{- range .StreamingMethods }}
	StreamProcedure{{ .Name }} StreamProcedure = "{{ .Name }}"
{{- end }}
)

// AllProcedures returns all available unary procedures
var AllProcedures = []Procedure{
{{- range .UnaryMethods }}
	Procedure{{ .Name }},
{{- end }}
}

// AllStreamProcedures returns all available streaming procedures
var AllStreamProcedures = []StreamProcedure{
{{- range .StreamingMethods }}
	StreamProcedure{{ .Name }},
{{- end }}
}

// subscriptionCounter generates unique subscription IDs
var subscriptionCounter atomic.Int64

// activeSubscriptions tracks active streaming subscriptions for cleanup
var activeSubscriptions sync.Map

// Call invokes a unary gRPC procedure with the given input
func (a *App) Call(procedure Procedure, input any) (any, error) {
	if a.daemon == nil {
		return nil, fmt.Errorf("daemon not initialized")
	}

	switch procedure {
{{- range .UnaryMethods }}
	case Procedure{{ .Name }}:
		return a.call{{ .Name }}(input)
{{- end }}
	default:
		return nil, fmt.Errorf("unknown procedure: %s", procedure)
	}
}

// Subscribe starts a streaming gRPC procedure and emits events to the frontend
// Returns a subscription ID that can be used to cancel the subscription
func (a *App) Subscribe(procedure StreamProcedure, input any) (int64, error) {
	if a.daemon == nil {
		return 0, fmt.Errorf("daemon not initialized")
	}

	switch procedure {
{{- range .StreamingMethods }}
	case StreamProcedure{{ .Name }}:
		return a.subscribe{{ .Name }}(input)
{{- end }}
	default:
		return 0, fmt.Errorf("unknown stream procedure: %s", procedure)
	}
}

// Unsubscribe cancels an active subscription
func (a *App) Unsubscribe(subscriptionID int64) {
	if cancel, ok := activeSubscriptions.LoadAndDelete(subscriptionID); ok {
		if cancelFn, ok := cancel.(func()); ok {
			cancelFn()
		}
	}
}
{{- range .UnaryMethods }}

func (a *App) call{{ .Name }}(input any) (any, error) {
	client := a.daemon.{{ .ClientName }}
	if client == nil {
		return nil, fmt.Errorf("{{ .ClientName | toLower }} client not connected")
	}

	req := &v1.{{ .RequestType }}{}
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal input: %w", err)
		}
		if err := json.Unmarshal(data, req); err != nil {
			return nil, fmt.Errorf("failed to unmarshal input: %w", err)
		}
	}

	resp, err := client.{{ .Name }}(a.ctx, req)
	if err != nil {
		return nil, err
	}

	return resp, nil
}
{{- end }}
{{- range .StreamingMethods }}

func (a *App) subscribe{{ .Name }}(input any) (int64, error) {
	client := a.daemon.{{ .ClientName }}
	if client == nil {
		return 0, fmt.Errorf("{{ .ClientName | toLower }} client not connected")
	}

	req := &v1.{{ .RequestType }}{}
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return 0, fmt.Errorf("failed to marshal input: %w", err)
		}
		if err := json.Unmarshal(data, req); err != nil {
			return 0, fmt.Errorf("failed to unmarshal input: %w", err)
		}
	}

	stream, err := client.{{ .Name }}(a.ctx, req)
	if err != nil {
		return 0, err
	}

	subscriptionID := subscriptionCounter.Add(1)
	eventName := fmt.Sprintf("stream:%s:%d", "{{ .Name }}", subscriptionID)

	// Track cancellation
	done := make(chan struct{})
	activeSubscriptions.Store(subscriptionID, func() { close(done) })

	// Start goroutine to read from stream and emit events
	go func() {
		defer activeSubscriptions.Delete(subscriptionID)

		for {
			select {
			case <-done:
				runtime.EventsEmit(a.ctx, eventName, map[string]any{
					"type": "cancelled",
				})
				return
			default:
				event, err := stream.Recv()
				if err == io.EOF {
					runtime.EventsEmit(a.ctx, eventName, map[string]any{
						"type": "end",
					})
					return
				}
				if err != nil {
					runtime.EventsEmit(a.ctx, eventName, map[string]any{
						"type":  "error",
						"error": err.Error(),
					})
					return
				}

				runtime.EventsEmit(a.ctx, eventName, map[string]any{
					"type": "data",
					"data": event,
				})
			}
		}
	}()

	return subscriptionID, nil
}
{{- end }}
`

	funcMap := template.FuncMap{
		"toLower": strings.ToLower,
	}

	t, err := template.New("bridge").Funcs(funcMap).Parse(tmpl)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, map[string]any{
		"UnaryMethods":     unaryMethods,
		"StreamingMethods": streamingMethods,
	}); err != nil {
		return err
	}

	return os.WriteFile("app_gen.go", buf.Bytes(), 0644)
}

func generateTypeScript(unaryMethods []Method, streamingMethods []Method, messages []Message, usedMessages map[string]bool) error {
	// Filter and sort messages
	var relevantMessages []Message
	for _, msg := range messages {
		if usedMessages[msg.Name] || len(msg.Fields) > 0 {
			relevantMessages = append(relevantMessages, msg)
		}
	}
	sort.Slice(relevantMessages, func(i, j int) bool {
		return relevantMessages[i].Name < relevantMessages[j].Name
	})

	tmpl := `// ============================================================================
// AUTO-GENERATED FILE - DO NOT EDIT
// Generated by: task generate
// ============================================================================

import { useCallback, useEffect, useRef, useState } from 'react';
import { Call, Subscribe, Unsubscribe } from '../../wailsjs/go/main/App';
import { EventsOn, EventsOff } from '../../wailsjs/runtime/runtime';

// ============================================================================
// Procedures (Unary RPCs)
// ============================================================================

export enum Procedure {
{{- range .UnaryMethods }}
  {{ .Name }} = '{{ .Name }}',
{{- end }}
}

// ============================================================================
// Stream Procedures (Streaming RPCs)
// ============================================================================

export enum StreamProcedure {
{{- range .StreamingMethods }}
  {{ .Name }} = '{{ .Name }}',
{{- end }}
}

// ============================================================================
// Request/Response/Event Types
// ============================================================================
{{- range .Messages }}

export interface {{ .Name }} {
{{- range .Fields }}
  {{ .JSONName }}{{ if .Optional }}?{{ end }}: {{ .Type }};
{{- end }}
{{- if eq (len .Fields) 0 }}
  // Empty message
{{- end }}
}
{{- end }}

// ============================================================================
// Procedure Type Mapping (Unary)
// ============================================================================

export interface ProcedureMap {
{{- range .UnaryMethods }}
  [Procedure.{{ .Name }}]: {
    input: {{ .RequestType }};
    output: {{ .ResponseType }};
  };
{{- end }}
}

// ============================================================================
// Stream Procedure Type Mapping
// ============================================================================

export interface StreamProcedureMap {
{{- range .StreamingMethods }}
  [StreamProcedure.{{ .Name }}]: {
    input: {{ .RequestType }};
    event: {{ .EventType }};
  };
{{- end }}
}

// ============================================================================
// Query Status & Result Types
// ============================================================================

export type QueryStatus = 'idle' | 'loading' | 'success' | 'error';
export type SubscriptionStatus = 'idle' | 'connecting' | 'connected' | 'error' | 'ended' | 'cancelled';

export interface QueryResult<TData> {
  data: TData | undefined;
  error: Error | undefined;
  status: QueryStatus;
  isIdle: boolean;
  isLoading: boolean;
  isSuccess: boolean;
  isError: boolean;
  refetch: () => Promise<void>;
}

export interface MutationResult<TData, TInput> {
  data: TData | undefined;
  error: Error | undefined;
  status: QueryStatus;
  isIdle: boolean;
  isLoading: boolean;
  isSuccess: boolean;
  isError: boolean;
  mutate: (input: TInput) => Promise<TData>;
  mutateAsync: (input: TInput) => Promise<TData>;
  reset: () => void;
}

export interface SubscriptionResult<TEvent> {
  status: SubscriptionStatus;
  error: Error | undefined;
  events: TEvent[];
  lastEvent: TEvent | undefined;
  isConnecting: boolean;
  isConnected: boolean;
  isError: boolean;
  isEnded: boolean;
  subscribe: () => void;
  unsubscribe: () => void;
  reset: () => void;
}

export interface QueryOptions<TData> {
  enabled?: boolean;
  onSuccess?: (data: TData) => void;
  onError?: (error: Error) => void;
  refetchInterval?: number;
  initialData?: TData;
}

export interface MutationOptions<TData> {
  onSuccess?: (data: TData) => void;
  onError?: (error: Error) => void;
  onMutate?: () => void;
  onSettled?: (data: TData | undefined, error: Error | undefined) => void;
}

export interface SubscriptionOptions<TEvent> {
  /** Auto-subscribe on mount (default: true) */
  enabled?: boolean;
  /** Called for each event received */
  onEvent?: (event: TEvent) => void;
  /** Called when stream ends normally */
  onEnd?: () => void;
  /** Called when stream errors */
  onError?: (error: Error) => void;
  /** Called when subscription is cancelled */
  onCancelled?: () => void;
  /** Max events to keep in history (default: 100, 0 = unlimited) */
  maxEvents?: number;
}

// ============================================================================
// Core RPC Function
// ============================================================================

export async function rpc<P extends Procedure>(
  procedure: P,
  input: ProcedureMap[P]['input']
): Promise<ProcedureMap[P]['output']> {
  return Call(procedure, input) as Promise<ProcedureMap[P]['output']>;
}

// ============================================================================
// useQuery - Auto-fetching queries
// ============================================================================

export function useQuery<P extends Procedure>(
  procedure: P,
  input: ProcedureMap[P]['input'],
  options?: QueryOptions<ProcedureMap[P]['output']>
): QueryResult<ProcedureMap[P]['output']> {
  type TData = ProcedureMap[P]['output'];

  const {
    enabled = true,
    onSuccess,
    onError,
    refetchInterval,
    initialData,
  } = options ?? {};

  const [data, setData] = useState<TData | undefined>(initialData);
  const [error, setError] = useState<Error | undefined>(undefined);
  const [status, setStatus] = useState<QueryStatus>(initialData ? 'success' : 'idle');

  const onSuccessRef = useRef(onSuccess);
  const onErrorRef = useRef(onError);
  const inputRef = useRef(input);
  onSuccessRef.current = onSuccess;
  onErrorRef.current = onError;
  inputRef.current = input;

  const execute = useCallback(async () => {
    setStatus('loading');
    setError(undefined);

    try {
      const result = await rpc(procedure, inputRef.current);
      setData(result);
      setStatus('success');
      onSuccessRef.current?.(result);
    } catch (err) {
      const error = err instanceof Error ? err : new Error(String(err));
      setError(error);
      setStatus('error');
      onErrorRef.current?.(error);
    }
  }, [procedure]);

  const inputKey = JSON.stringify(input);

  useEffect(() => {
    if (enabled) {
      execute();
    }
  }, [enabled, execute, inputKey]);

  useEffect(() => {
    if (!refetchInterval || !enabled) return;
    const interval = setInterval(execute, refetchInterval);
    return () => clearInterval(interval);
  }, [refetchInterval, enabled, execute]);

  return {
    data,
    error,
    status,
    isIdle: status === 'idle',
    isLoading: status === 'loading',
    isSuccess: status === 'success',
    isError: status === 'error',
    refetch: execute,
  };
}

// ============================================================================
// useMutation - Manual mutations
// ============================================================================

export function useMutation<P extends Procedure>(
  procedure: P,
  options?: MutationOptions<ProcedureMap[P]['output']>
): MutationResult<ProcedureMap[P]['output'], ProcedureMap[P]['input']> {
  type TData = ProcedureMap[P]['output'];
  type TInput = ProcedureMap[P]['input'];

  const { onSuccess, onError, onMutate, onSettled } = options ?? {};

  const [data, setData] = useState<TData | undefined>(undefined);
  const [error, setError] = useState<Error | undefined>(undefined);
  const [status, setStatus] = useState<QueryStatus>('idle');

  const onSuccessRef = useRef(onSuccess);
  const onErrorRef = useRef(onError);
  const onMutateRef = useRef(onMutate);
  const onSettledRef = useRef(onSettled);
  onSuccessRef.current = onSuccess;
  onErrorRef.current = onError;
  onMutateRef.current = onMutate;
  onSettledRef.current = onSettled;

  const mutateAsync = useCallback(
    async (input: TInput): Promise<TData> => {
      setStatus('loading');
      setError(undefined);
      onMutateRef.current?.();

      try {
        const result = await rpc(procedure, input);
        setData(result);
        setStatus('success');
        onSuccessRef.current?.(result);
        onSettledRef.current?.(result, undefined);
        return result;
      } catch (err) {
        const error = err instanceof Error ? err : new Error(String(err));
        setError(error);
        setStatus('error');
        onErrorRef.current?.(error);
        onSettledRef.current?.(undefined, error);
        throw error;
      }
    },
    [procedure]
  );

  const mutate = useCallback(
    (input: TInput): Promise<TData> => {
      return mutateAsync(input).catch(() => undefined as unknown as TData);
    },
    [mutateAsync]
  );

  const reset = useCallback(() => {
    setData(undefined);
    setError(undefined);
    setStatus('idle');
  }, []);

  return {
    data,
    error,
    status,
    isIdle: status === 'idle',
    isLoading: status === 'loading',
    isSuccess: status === 'success',
    isError: status === 'error',
    mutate,
    mutateAsync,
    reset,
  };
}

// ============================================================================
// useLazyQuery - Manually triggered queries
// ============================================================================

export function useLazyQuery<P extends Procedure>(
  procedure: P,
  options?: MutationOptions<ProcedureMap[P]['output']>
): MutationResult<ProcedureMap[P]['output'], ProcedureMap[P]['input']> {
  return useMutation(procedure, options);
}

// ============================================================================
// useSubscription - Streaming RPCs
// ============================================================================

/**
 * Hook for streaming RPC subscriptions.
 *
 * @example
 * ` + "```" + `tsx
 * const { events, lastEvent, status, subscribe, unsubscribe } = useSubscription(
 *   'MountCollection',
 *   { collection_id: collectionId },
 *   {
 *     onEvent: (event) => {
 *       if (event.progress) console.log('Progress:', event.progress.file_path);
 *       if (event.complete) console.log('Complete!');
 *       if (event.error) console.error('Error:', event.error.message);
 *     },
 *     onEnd: () => console.log('Stream ended'),
 *   }
 * );
 * ` + "```" + `
 */
export function useSubscription<P extends StreamProcedure>(
  procedure: P,
  input: StreamProcedureMap[P]['input'],
  options?: SubscriptionOptions<StreamProcedureMap[P]['event']>
): SubscriptionResult<StreamProcedureMap[P]['event']> {
  type TEvent = StreamProcedureMap[P]['event'];

  const {
    enabled = true,
    onEvent,
    onEnd,
    onError,
    onCancelled,
    maxEvents = 100,
  } = options ?? {};

  const [status, setStatus] = useState<SubscriptionStatus>('idle');
  const [error, setError] = useState<Error | undefined>(undefined);
  const [events, setEvents] = useState<TEvent[]>([]);
  const [lastEvent, setLastEvent] = useState<TEvent | undefined>(undefined);

  const subscriptionIdRef = useRef<number | null>(null);
  const inputRef = useRef(input);
  const onEventRef = useRef(onEvent);
  const onEndRef = useRef(onEnd);
  const onErrorRef = useRef(onError);
  const onCancelledRef = useRef(onCancelled);

  inputRef.current = input;
  onEventRef.current = onEvent;
  onEndRef.current = onEnd;
  onErrorRef.current = onError;
  onCancelledRef.current = onCancelled;

  const subscribe = useCallback(async () => {
    if (subscriptionIdRef.current !== null) {
      return; // Already subscribed
    }

    setStatus('connecting');
    setError(undefined);

    try {
      const subId = await Subscribe(procedure, inputRef.current);
      subscriptionIdRef.current = subId;
      setStatus('connected');

      const eventName = ` + "`stream:${procedure}:${subId}`" + `;

      EventsOn(eventName, (payload: { type: string; data?: TEvent; error?: string }) => {
        switch (payload.type) {
          case 'data':
            if (payload.data) {
              setLastEvent(payload.data);
              setEvents((prev) => {
                const next = [...prev, payload.data!];
                return maxEvents > 0 && next.length > maxEvents
                  ? next.slice(-maxEvents)
                  : next;
              });
              onEventRef.current?.(payload.data);
            }
            break;
          case 'end':
            setStatus('ended');
            subscriptionIdRef.current = null;
            EventsOff(eventName);
            onEndRef.current?.();
            break;
          case 'error':
            setStatus('error');
            setError(new Error(payload.error || 'Stream error'));
            subscriptionIdRef.current = null;
            EventsOff(eventName);
            onErrorRef.current?.(new Error(payload.error || 'Stream error'));
            break;
          case 'cancelled':
            setStatus('cancelled');
            subscriptionIdRef.current = null;
            EventsOff(eventName);
            onCancelledRef.current?.();
            break;
        }
      });
    } catch (err) {
      const error = err instanceof Error ? err : new Error(String(err));
      setError(error);
      setStatus('error');
      onErrorRef.current?.(error);
    }
  }, [procedure, maxEvents]);

  const unsubscribe = useCallback(() => {
    if (subscriptionIdRef.current !== null) {
      Unsubscribe(subscriptionIdRef.current);
      subscriptionIdRef.current = null;
    }
  }, []);

  const reset = useCallback(() => {
    unsubscribe();
    setStatus('idle');
    setError(undefined);
    setEvents([]);
    setLastEvent(undefined);
  }, [unsubscribe]);

  // Auto-subscribe on mount if enabled
  useEffect(() => {
    if (enabled) {
      subscribe();
    }
    return () => {
      unsubscribe();
    };
  }, [enabled, subscribe, unsubscribe]);

  return {
    status,
    error,
    events,
    lastEvent,
    isConnecting: status === 'connecting',
    isConnected: status === 'connected',
    isError: status === 'error',
    isEnded: status === 'ended',
    subscribe,
    unsubscribe,
    reset,
  };
}
`

	t, err := template.New("typescript").Parse(tmpl)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, map[string]any{
		"UnaryMethods":     unaryMethods,
		"StreamingMethods": streamingMethods,
		"Messages":         relevantMessages,
	}); err != nil {
		return err
	}

	grpcDir := filepath.Join("frontend", "src", "grpc")
	if err := os.MkdirAll(grpcDir, 0755); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(grpcDir, "rpc.ts"), buf.Bytes(), 0644); err != nil {
		return err
	}

	// Generate index.ts that re-exports everything from rpc.ts
	indexTmpl := `// ============================================================================
// AUTO-GENERATED FILE - DO NOT EDIT
// Generated by: task generate
// ============================================================================

// Re-export everything from rpc.ts
export {
  // Procedures
  Procedure,
  StreamProcedure,
  // Hooks
  useQuery,
  useMutation,
  useLazyQuery,
  useSubscription,
  // Core function
  rpc,
  // Types
  type QueryStatus,
  type SubscriptionStatus,
  type QueryResult,
  type MutationResult,
  type SubscriptionResult,
  type QueryOptions,
  type MutationOptions,
  type SubscriptionOptions,
  type ProcedureMap,
  type StreamProcedureMap,
  // Message types
{{- range .Messages }}
  type {{ .Name }},
{{- end }}
} from './rpc';
`

	indexT, err := template.New("index").Parse(indexTmpl)
	if err != nil {
		return err
	}

	var indexBuf bytes.Buffer
	if err := indexT.Execute(&indexBuf, map[string]any{
		"Messages": relevantMessages,
	}); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(grpcDir, "index.ts"), indexBuf.Bytes(), 0644)
}
