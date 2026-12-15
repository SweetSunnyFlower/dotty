package actions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/google/uuid"
)

type agentSuspendedError struct {
	ItemID         string
	Kind           string
	AlreadyDecided bool
}

func (e *agentSuspendedError) Error() string {
	return "agent paused for " + e.Kind
}

func agentSuspension(err error) (*agentSuspendedError, bool) {
	var suspended *agentSuspendedError
	return suspended, errors.As(err, &suspended)
}

type toolCallIDContextKey struct{}

func withToolCallID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, toolCallIDContextKey{}, id)
}

func toolCallIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(toolCallIDContextKey{}).(string)
	return id
}

func waitpointToken(ctx context.Context, tc ToolContext) string {
	callID := toolCallIDFromContext(ctx)
	if callID == "" || tc.RunID == "" {
		return uuid.NewString()
	}
	digest := sha256.Sum256([]byte(tc.RunID + "\x00" + callID))
	return "wp-" + hex.EncodeToString(digest[:16])
}
