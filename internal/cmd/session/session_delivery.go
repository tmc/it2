package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tmc/it2/internal/sessionstate"
	pb "github.com/tmc/it2/proto"
)

type deliveryClient interface {
	GetScreenContents(context.Context, string) (*pb.GetBufferResponse, error)
	SendText(context.Context, string, string) error
}

// changedScreenText excludes the unchanged prefix and suffix, including text
// in the transcript that predates this send.
func changedScreenText(before, after string) string {
	prefix := 0
	for prefix < len(before) && prefix < len(after) && before[prefix] == after[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(before)-prefix && suffix < len(after)-prefix && before[len(before)-suffix-1] == after[len(after)-suffix-1] {
		suffix++
	}
	delta := after[prefix : len(after)-suffix]
	// A redraw can change both ends of the screen while leaving transcript
	// lines between them untouched. Those lines are not delivery evidence.
	oldLines := make(map[string]int)
	for _, line := range strings.Split(before, "\n") {
		oldLines[line]++
	}
	var changed []string
	for _, line := range strings.Split(delta, "\n") {
		if oldLines[line] > 0 {
			oldLines[line]--
			continue
		}
		changed = append(changed, line)
	}
	return strings.Join(changed, "\n")
}

func deliveryPause(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func confirmTextDelivery(ctx context.Context, c deliveryClient, id, text string, opts confirmationOptions) (DeliveryResult, error) {
	result := DeliveryResult{Status: "unconfirmed", ExitCode: 3, Message: "Could not confirm delivery; check the composer before resending"}
	before, typed, err := initialDeliverySend(ctx, c, id, text, opts)
	result.Typed = typed
	result.Revision = screenRevision(before)
	if err != nil {
		var mismatch *preconditionError
		if errors.As(err, &mismatch) && err == mismatch {
			result.Status, result.ExitCode, result.Message = "condition-failed", 4, mismatch.message
			return result, nil
		}
		return result, err
	}
	conditional := opts.expectedComposer != nil || opts.expectedRevision != ""
	observedRevision := result.Revision
	timeout := opts.confirmationTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	interval := opts.delayBeforeCheck
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	for attempt := 0; attempt <= opts.maxRetries; attempt++ {
		if attempt > 0 {
			if err := deliveryPause(ctx, opts.retryDelay); err != nil {
				return result, err
			}
		}
		pollCtx, cancel := context.WithTimeout(ctx, timeout)
		for {
			after, readErr := c.GetScreenContents(pollCtx, id)
			if readErr != nil {
				if pollCtx.Err() != nil && ctx.Err() == nil {
					break
				}
				cancel()
				return result, fmt.Errorf("read delivery screen: %w", readErr)
			}
			observedRevision = screenRevision(after)
			result.Composer = nil
			if composer, err := sessionstate.ParseComposer(formatScreenResponse(after)); err == nil {
				result.Composer = &composer
			}
			status := analyzeTextDelivery(before, after, text, id)
			if text == "" {
				status = "success"
			}
			switch status {
			case "success", "tui-collapsed", "tui-tail":
				result.Seen, result.Delivered = true, true
				result.Status, result.ExitCode, result.Message = "success", 0, "Text delivery confirmed"
			case "partial":
				result.Delivered = true
				result.Status, result.ExitCode, result.Message = "partial", 2, "Text partially delivered; check the composer before resending"
			}
			if result.Seen {
				break
			}
			if err := deliveryPause(pollCtx, interval); err != nil {
				break
			}
		}
		cancel()
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if result.Seen {
			break
		}
	}
	if opts.terminator != "" && (result.Seen || opts.submit == "always") {
		if err := deliveryPause(ctx, opts.delayBeforeTerminator); err != nil {
			return result, err
		}
		if conditional {
			transactional := c.(transactionClient)
			_, submitted, err := conditionalSend(ctx, transactional, id, opts.terminator, nil, observedRevision, "")
			result.Submitted = submitted
			if err != nil {
				var mismatch *preconditionError
				if errors.As(err, &mismatch) && err == mismatch {
					result.Status, result.ExitCode, result.Message = "condition-failed", 4, mismatch.message
					return result, nil
				}
				return result, err
			}
		} else if err := c.SendText(ctx, id, opts.terminator); err != nil {
			return result, fmt.Errorf("send terminator: %w", err)
		}
		result.Submitted = true
	} else if opts.terminator != "" {
		result.Message += "; line terminator not sent"
	}
	return result, nil
}
