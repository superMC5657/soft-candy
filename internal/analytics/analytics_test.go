package analytics

import (
	"context"
	"errors"
	"testing"
)

type captureComponent struct {
	name string
	req  *Request
	err  error
}

func (c *captureComponent) Name() string {
	return c.name
}

func (c *captureComponent) Handle(_ context.Context, req Request) error {
	c.req = &req
	return c.err
}

func TestRegistryRoutesByAppSlug(t *testing.T) {
	fallback := &captureComponent{name: "fallback"}
	some := &captureComponent{name: "some-app"}
	r := NewRegistry(fallback)
	r.Register("some-app", some)

	ctx := context.Background()
	if err := r.Handle(ctx, Request{AppSlug: "some-app", Payload: []byte(`{"a":1}`)}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if some.req == nil || some.req.AppSlug != "some-app" {
		t.Fatalf("some-app component not called: %+v", some.req)
	}
	if fallback.req != nil {
		t.Fatalf("fallback should not be called for registered app: %+v", fallback.req)
	}

	if err := r.Handle(ctx, Request{AppSlug: "new-app", Payload: []byte(`{}`)}); err != nil {
		t.Fatalf("Handle fallback: %v", err)
	}
	if fallback.req == nil || fallback.req.AppSlug != "new-app" {
		t.Fatalf("fallback not called: %+v", fallback.req)
	}
}

func TestRegistryReturnsComponentError(t *testing.T) {
	want := errors.New("parse failed")
	r := NewRegistry(&captureComponent{name: "fallback", err: want})
	if err := r.Handle(context.Background(), Request{AppSlug: "app", Payload: []byte(`{}`)}); !errors.Is(err, want) {
		t.Fatalf("Handle error = %v, want %v", err, want)
	}
}
