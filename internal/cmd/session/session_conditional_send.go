package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/tmc/it2/internal/sessionstate"
	pb "github.com/tmc/it2/proto"
	"google.golang.org/protobuf/proto"
)

type transactionClient interface {
	deliveryClient
	SendRequest(context.Context, *pb.ClientOriginatedMessage) (*pb.ServerOriginatedMessage, error)
}

func screenRevision(screen *pb.GetBufferResponse) string {
	if screen == nil {
		return ""
	}
	data, _ := (proto.MarshalOptions{Deterministic: true}).Marshal(screen)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func changeTransaction(ctx context.Context, c transactionClient, begin bool) error {
	response, err := c.SendRequest(ctx, &pb.ClientOriginatedMessage{Submessage: &pb.ClientOriginatedMessage_TransactionRequest{
		TransactionRequest: &pb.TransactionRequest{Begin: &begin},
	}})
	if err != nil {
		return fmt.Errorf("change transaction: %w", err)
	}
	if response.GetTransactionResponse() == nil || response.GetTransactionResponse().GetStatus() != pb.TransactionResponse_OK {
		return fmt.Errorf("change transaction: rejected or missing response")
	}
	return nil
}

func conditionalSend(ctx context.Context, c transactionClient, id, text string, expectedComposer *string, expectedRevision, terminator string) (screen *pb.GetBufferResponse, typed bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := changeTransaction(ctx, c, true); err != nil {
		return nil, false, err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if cleanupErr := changeTransaction(cleanupCtx, c, false); cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
	}()
	screen, err = c.GetScreenContents(ctx, id)
	if err != nil {
		return screen, false, fmt.Errorf("read conditional screen: %w", err)
	}
	if expectedRevision != "" && screenRevision(screen) != expectedRevision {
		return screen, false, &preconditionError{message: "screen revision changed"}
	}
	if expectedComposer != nil {
		composer, parseErr := sessionstate.ParseComposer(formatScreenResponse(screen))
		if parseErr != nil {
			return screen, false, &preconditionError{message: "composer unavailable: " + parseErr.Error()}
		}
		if composer.Text != *expectedComposer {
			return screen, false, &preconditionError{message: "composer changed"}
		}
	}
	if err := c.SendText(ctx, id, text); err != nil {
		return screen, false, fmt.Errorf("send conditional text: %w", err)
	}
	typed = true
	if terminator != "" {
		if err := c.SendText(ctx, id, terminator); err != nil {
			return screen, typed, fmt.Errorf("send conditional terminator: %w", err)
		}
	}
	return screen, typed, nil
}

func initialDeliverySend(ctx context.Context, c deliveryClient, id, text string, opts confirmationOptions) (*pb.GetBufferResponse, bool, error) {
	if opts.expectedComposer != nil || opts.expectedRevision != "" {
		transactional, ok := c.(transactionClient)
		if !ok {
			return nil, false, fmt.Errorf("conditional send requires transactions")
		}
		return conditionalSend(ctx, transactional, id, text, opts.expectedComposer, opts.expectedRevision, "")
	}
	before, err := c.GetScreenContents(ctx, id)
	if err != nil {
		return before, false, fmt.Errorf("read initial screen: %w", err)
	}
	if err := c.SendText(ctx, id, text); err != nil {
		return before, false, fmt.Errorf("send text: %w", err)
	}
	return before, true, nil
}
