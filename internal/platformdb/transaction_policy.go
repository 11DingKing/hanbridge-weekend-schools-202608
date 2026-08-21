package platformdb

import "context"

func transactionContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return context.Background()
}
