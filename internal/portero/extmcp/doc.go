// Package extmcp es el contrato con el que agentgateway le pregunta a COGO antes
// de cada llamada MCP (CheckRequest) y le cuenta el resultado (CheckResponse).
// El .proto se copia tal cual de agentgateway; el código se genera.
//
// Para regenerar hace falta protoc (por ejemplo, `pip install grpcio-tools`),
// protoc-gen-go v1.36.6 y protoc-gen-go-grpc v1.5.1 en el PATH.
//
//go:generate python -m grpc_tools.protoc -I . --go_out=. --go_opt=paths=source_relative --go_opt='Mext_mcp.proto=github.com/diegoparras/cogo/internal/portero/extmcp;extmcp' --go-grpc_out=. --go-grpc_opt=paths=source_relative --go-grpc_opt='Mext_mcp.proto=github.com/diegoparras/cogo/internal/portero/extmcp;extmcp' ext_mcp.proto
package extmcp
