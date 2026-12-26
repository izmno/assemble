package httpapi_test

import "context"

type stubDocs struct{}

func (stubDocs) StoreMarkdown(context.Context, string, string) (string, int, error) {
	return "99999999-9999-4999-8999-999999999999", 1, nil
}
