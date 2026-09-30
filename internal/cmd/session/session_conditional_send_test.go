package session

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	pb "github.com/tmc/it2/proto"
)

type transactionStub struct {
	*deliveryStub
	operations       []string
	beginErr, endErr error
}

func (c *transactionStub) SendRequest(ctx context.Context, msg *pb.ClientOriginatedMessage) (*pb.ServerOriginatedMessage, error) {
	begin := msg.GetTransactionRequest().GetBegin()
	operation := "end"
	err := c.endErr
	if begin {
		operation, err = "begin", c.beginErr
	}
	c.operations = append(c.operations, operation)
	if err != nil {
		return nil, err
	}
	status := pb.TransactionResponse_OK
	return &pb.ServerOriginatedMessage{Submessage: &pb.ServerOriginatedMessage_TransactionResponse{TransactionResponse: &pb.TransactionResponse{Status: &status}}}, nil
}
func (c *transactionStub) GetScreenContents(ctx context.Context, id string) (*pb.GetBufferResponse, error) {
	c.operations = append(c.operations, "read")
	return c.deliveryStub.GetScreenContents(ctx, id)
}
func (c *transactionStub) SendText(ctx context.Context, id, text string) error {
	c.operations = append(c.operations, "send")
	return c.deliveryStub.SendText(ctx, id, text)
}

func TestConditionalSend(t *testing.T) {
	failure := errors.New("request failed")
	screen := &pb.GetBufferResponse{Contents: []*pb.LineContents{{Text: strPtr("❯ draft")}}}
	for _, tt := range []struct {
		name, content, revision            string
		composer                           *string
		beginErr, readErr, sendErr, endErr error
		typed, fail                        bool
		operations                         []string
	}{
		{name: "composer matches", content: "❯ draft", composer: strPtr("draft"), typed: true, operations: []string{"begin", "read", "send", "end"}},
		{name: "empty matches", content: "❯ ", composer: strPtr(""), typed: true, operations: []string{"begin", "read", "send", "end"}},
		{name: "draft mismatch", content: "❯ draft", composer: strPtr(""), fail: true, operations: []string{"begin", "read", "end"}},
		{name: "unknown screen", content: "working", composer: strPtr(""), fail: true, operations: []string{"begin", "read", "end"}},
		{name: "revision matches", content: "❯ draft", revision: screenRevision(screen), typed: true, operations: []string{"begin", "read", "send", "end"}},
		{name: "revision changed", content: "❯ other", revision: screenRevision(screen), fail: true, operations: []string{"begin", "read", "end"}},
		{name: "begin failure", beginErr: failure, fail: true, operations: []string{"begin"}},
		{name: "read failure", readErr: failure, fail: true, operations: []string{"begin", "read", "end"}},
		{name: "send failure", sendErr: failure, fail: true, operations: []string{"begin", "read", "send", "end"}},
		{name: "end failure after typing", endErr: failure, typed: true, fail: true, operations: []string{"begin", "read", "send", "end"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &transactionStub{deliveryStub: &deliveryStub{screens: []string{tt.content}, readErr: tt.readErr, sendErr: tt.sendErr}, beginErr: tt.beginErr, endErr: tt.endErr}
			_, typed, err := conditionalSend(context.Background(), c, "id", "new", tt.composer, tt.revision, "")
			if typed != tt.typed || (err != nil) != tt.fail {
				t.Errorf("typed = %v, error = %v", typed, err)
			}
			if !reflect.DeepEqual(c.operations, tt.operations) {
				t.Errorf("operations = %v, want %v", c.operations, tt.operations)
			}
		})
	}
}

func TestConditionalSubmissionRechecksScreen(t *testing.T) {
	for _, tt := range []struct {
		name, final string
		submitted   bool
	}{
		{"unchanged", "❯ hello", true},
		{"changed before enter", "❯ different draft", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &transactionStub{deliveryStub: &deliveryStub{screens: []string{"❯ ", "❯ hello", tt.final}}}
			got, err := confirmTextDelivery(context.Background(), c, "id", "hello", confirmationOptions{
				expectedComposer: strPtr(""), terminator: "\r", confirmationTimeout: time.Second,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got.Submitted != tt.submitted {
				t.Errorf("verdict = %#v", got)
			}
			want := []string{"hello"}
			if tt.submitted {
				want = append(want, "\r")
			}
			if !reflect.DeepEqual(c.sends, want) {
				t.Errorf("sends = %q, want %q", c.sends, want)
			}
			if !tt.submitted && got.ExitCode != 4 {
				t.Errorf("exit code = %d, want 4", got.ExitCode)
			}
			if got.Revision == "" {
				t.Error("missing initial revision")
			}
		})
	}
}

func TestScreenRevision(t *testing.T) {
	before := &pb.GetBufferResponse{Contents: []*pb.LineContents{{Text: strPtr("hello")}}}
	after := &pb.GetBufferResponse{Contents: []*pb.LineContents{{Text: strPtr("other")}}}
	if got := screenRevision(before); len(got) != 64 || got == screenRevision(after) {
		t.Errorf("revision = %q", got)
	}
	if screenRevision(before) != screenRevision(before) {
		t.Fatal("revision not deterministic")
	}
}

func TestConditionalSettings(t *testing.T) {
	for _, tt := range []struct {
		name, value string
		fail        bool
	}{
		{"if-screen", "bad", true},
		{"if-screen", "", true},
		{"if-screen", screenRevision(&pb.GetBufferResponse{}), false},
		{"expect-composer", "", false},
		{"expect-composer", "draft", false},
	} {
		t.Run(tt.name+tt.value, func(t *testing.T) {
			cmd := newSendTextCommand()
			if err := cmd.Flags().Set(tt.name, tt.value); err != nil {
				t.Fatal(err)
			}
			settings, err := gatherSendTextSettings(cmd)
			if (err != nil) != tt.fail {
				t.Errorf("error = %v, want failure %v", err, tt.fail)
			}
			if tt.name == "expect-composer" && (settings.expectedComposer == nil || *settings.expectedComposer != tt.value) {
				t.Error("explicit composer expectation lost")
			}
		})
	}
}

func TestConditionalRejectionReceipt(t *testing.T) {
	c := &transactionStub{deliveryStub: &deliveryStub{screens: []string{"❯ human draft"}}}
	got, err := confirmTextDelivery(context.Background(), c, "id", "hello", confirmationOptions{expectedComposer: strPtr("")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Typed || got.Submitted || got.ExitCode != 4 || got.Revision == "" {
		t.Errorf("verdict = %#v", got)
	}
	if len(c.sends) != 0 {
		t.Errorf("unexpected sends: %q", c.sends)
	}
}

func TestConditionalReleaseOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := &transactionStub{deliveryStub: &deliveryStub{screens: []string{"❯ "}}}
	_, typed, err := conditionalSend(ctx, c, "id", "hello", strPtr(""), "", "")
	if !errors.Is(err, context.Canceled) || typed {
		t.Errorf("typed = %v, error = %v", typed, err)
	}
	if want := []string{"begin", "read", "end"}; !reflect.DeepEqual(c.operations, want) {
		t.Errorf("operations = %v, want %v", c.operations, want)
	}
}

func TestConditionalTextAndTerminatorAreSeparateRequests(t *testing.T) {
	c := &transactionStub{deliveryStub: &deliveryStub{screens: []string{"❯ "}}}
	_, typed, err := conditionalSend(context.Background(), c, "id", "callback", strPtr(""), "", "\r")
	if err != nil {
		t.Fatal(err)
	}
	if !typed {
		t.Fatal("text not typed")
	}
	if want := []string{"callback", "\r"}; !reflect.DeepEqual(c.sends, want) {
		t.Errorf("sends = %q, want %q", c.sends, want)
	}
	if want := []string{"begin", "read", "send", "send", "end"}; !reflect.DeepEqual(c.operations, want) {
		t.Errorf("operations = %v, want %v", c.operations, want)
	}
}
