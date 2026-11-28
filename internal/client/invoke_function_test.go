package client

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	pb "github.com/tmc/it2/proto"
	"google.golang.org/protobuf/proto"
)

func TestInvokeFunctionWire(t *testing.T) {
	for _, tt := range []struct {
		name   string
		result string
		status pb.InvokeFunctionResponse_Status
	}{
		{"status", `{"status":"error","detail":null,"background_tasks":2,"turn_open":false}`, 0},
		{"count", `3`, 0},
		{"null", `null`, 0},
		{"empty legacy success", ``, 0},
		{"missing built-in", ``, pb.InvokeFunctionResponse_FAILED},
		{"missing target", ``, pb.InvokeFunctionResponse_INVALID_ID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requests := make(chan *pb.InvokeFunctionRequest, 1)
			upgrader := websocket.Upgrader{}
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer conn.Close()
				_, data, err := conn.ReadMessage()
				if err != nil {
					return
				}
				var request pb.ClientOriginatedMessage
				if err := proto.Unmarshal(data, &request); err != nil {
					return
				}
				requests <- request.GetInvokeFunctionRequest()
				response := &pb.InvokeFunctionResponse{Disposition: &pb.InvokeFunctionResponse_Success_{Success: &pb.InvokeFunctionResponse_Success{JsonResult: proto.String(tt.result)}}}
				if tt.status != 0 {
					response.Disposition = &pb.InvokeFunctionResponse_Error_{Error: &pb.InvokeFunctionResponse_Error{Status: tt.status.Enum(), ErrorReason: proto.String("server reason")}}
				}
				data, err = proto.Marshal(&pb.ServerOriginatedMessage{Id: request.Id, Submessage: &pb.ServerOriginatedMessage_InvokeFunctionResponse{InvokeFunctionResponse: response}})
				if err == nil {
					_ = conn.WriteMessage(websocket.BinaryMessage, data)
				}
				// Keep the connection until the client has consumed its reply.
				_, _, _ = conn.ReadMessage()
			})}
			// Exercise the real HTTP upgrade and WebSocket frames without binding
			// a host port. This also works in sandboxes that disallow listeners.
			serverConn, clientConn := net.Pipe()
			listener := &pipeListener{conn: serverConn, ready: make(chan net.Conn, 1), done: make(chan struct{})}
			listener.ready <- serverConn
			go func() { _ = server.Serve(listener) }()
			defer server.Close()
			defer clientConn.Close()
			dialer := websocket.Dialer{NetDialContext: func(context.Context, string, string) (net.Conn, error) {
				return clientConn, nil
			}}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			conn, _, err := dialer.DialContext(ctx, "ws://iterm2.test", nil)
			if err != nil {
				t.Fatal(err)
			}
			c := New("")
			c.conn = conn
			go c.readMessages()
			defer c.Close()
			id := "D738E19D-67B9-4978-A0F0-CD306145F740"
			invocation := `iterm2.add_clipping(type: "review", title: "quote\"", detail: "-detail\n")`
			result, err := c.InvokeFunction(ctx, invocation, &id, nil, nil, 5)
			if tt.status != 0 {
				var functionErr *FunctionError
				if !errors.As(err, &functionErr) || functionErr.Status != tt.status.String() {
					t.Fatalf("error = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if tt.name == "status" {
				status, ok := result.(map[string]interface{})
				if !ok || status["status"] != "error" || status["background_tasks"] != float64(2) || status["turn_open"] != false {
					t.Fatalf("result = %#v", result)
				}
			}
			select {
			case request := <-requests:
				if request.GetInvocation() != invocation || request.GetSession().GetSessionId() != id || request.GetTimeout() != 5 {
					t.Fatalf("request = %v", request)
				}
			case <-ctx.Done():
				t.Fatal("no request")
			}
		})
	}
}

// pipeListener serves one in-memory connection to the HTTP server.
type pipeListener struct {
	conn  net.Conn
	ready chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.ready:
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() {
		close(l.done)
		l.conn.Close()
	})
	return nil
}

func (l *pipeListener) Addr() net.Addr { return l.conn.LocalAddr() }
