package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGetOrLoadSharesLoadAndSurvivesFirstCallerCancel(t *testing.T) {
	c := New(1024, nil)
	var calls atomic.Int32
	release := make(chan struct{})
	load := func(ctx context.Context) (string, error) {
		calls.Add(1)
		select {
		case <-release:
			return "ok", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}

	firstCtx, cancelFirst := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	go func() {
		_, err := GetOrLoad(firstCtx, c, "k", time.Minute, 0, load)
		firstDone <- err
	}()
	time.Sleep(30 * time.Millisecond) // first caller owns the in-flight load

	var wg sync.WaitGroup
	results := make([]string, 4)
	errs := make([]error, 4)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = GetOrLoad(context.Background(), c, "k", time.Minute, 0, load)
		}()
	}
	time.Sleep(30 * time.Millisecond)
	cancelFirst() // the client that started the load hangs up; waiters must not fail
	if err := <-firstDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("first caller err = %v, want context.Canceled", err)
	}
	close(release)
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i] != "ok" {
			t.Fatalf("waiter %d got (%q, %v), want (ok, nil)", i, results[i], errs[i])
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader ran %d times, want 1", n)
	}
	// Result is cached now.
	v, err := GetOrLoad(context.Background(), c, "k", time.Minute, 0, func(context.Context) (string, error) {
		t.Fatal("unexpected reload")
		return "", nil
	})
	if err != nil || v != "ok" {
		t.Fatalf("cached read = (%q, %v)", v, err)
	}
}

func TestGetOrLoadCallerDeadlineDoesNotWaitForSlowLoader(t *testing.T) {
	c := New(1024, nil)
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := GetOrLoad(ctx, c, "slow", time.Minute, 0, func(context.Context) (int, error) {
		<-release
		return 1, nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("caller blocked for %v", time.Since(start))
	}
}

func TestGetOrLoadSameKeyDifferentTypes(t *testing.T) {
	type payload struct{ N int }
	c := New(1024, nil)
	release := make(chan struct{})
	var wg sync.WaitGroup
	var asValue payload
	var asPtr *payload
	var errV, errP error
	wg.Add(2)
	go func() {
		defer wg.Done()
		asValue, errV = GetOrLoad(context.Background(), c, "shared", time.Minute, 0, func(context.Context) (payload, error) {
			<-release
			return payload{N: 7}, nil
		})
	}()
	time.Sleep(20 * time.Millisecond)
	go func() {
		defer wg.Done()
		asPtr, errP = GetOrLoad(context.Background(), c, "shared", time.Minute, 0, func(context.Context) (*payload, error) {
			<-release
			return &payload{N: 7}, nil
		})
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait() // would panic with a failed type assertion before the type-qualified flight key
	if errV != nil || errP != nil || asValue.N != 7 || asPtr == nil || asPtr.N != 7 {
		t.Fatalf("got (%+v,%v) (%+v,%v)", asValue, errV, asPtr, errP)
	}
}

func TestGetOrLoadRecoversLoaderPanic(t *testing.T) {
	c := New(1024, nil)
	_, err := GetOrLoad(context.Background(), c, "boom", time.Minute, 0, func(context.Context) (int, error) {
		panic("kaboom")
	})
	if err == nil {
		t.Fatal("expected an error from a panicking loader")
	}
}

func TestGetOrLoadDoesNotCacheErrors(t *testing.T) {
	c := New(1024, nil)
	var calls int
	load := func(context.Context) (int, error) {
		calls++
		if calls == 1 {
			return 0, errors.New("transient")
		}
		return 42, nil
	}
	if _, err := GetOrLoad(context.Background(), c, "e", time.Minute, 0, load); err == nil {
		t.Fatal("first call should fail")
	}
	v, err := GetOrLoad(context.Background(), c, "e", time.Minute, 0, load)
	if err != nil || v != 42 {
		t.Fatalf("second call = (%d, %v)", v, err)
	}
}
