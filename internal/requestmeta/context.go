package requestmeta

import "context"

type key string

const metadataKey key = "request_metadata"

func requestMetadataKey() key {
	return metadataKey
}

func actorMetadataKey() key {
	return metadataKey
}

type Actor struct {
	UserID   string
	Username string
	Role     string
}

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestMetadataKey(), id)
}
func RequestID(ctx context.Context) string {
	value, _ := ctx.Value(requestMetadataKey()).(string)
	return value
}
func WithActor(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorMetadataKey(), actor)
}
func ActorFrom(ctx context.Context) (Actor, bool) {
	value, ok := ctx.Value(actorMetadataKey()).(Actor)
	return value, ok
}
