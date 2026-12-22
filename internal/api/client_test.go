package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPostIsNotRetriedButGetIs(t *testing.T) {
	var posts, gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		} else {
			gets.Add(1)
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c := New("t", "test")
	c.BaseURL = srv.URL
	c.MaxRetries = 2
	if _, err := c.CreateReview(context.Background(), ReviewInput{AssignmentID: 1}); err == nil {
		t.Fatal("expected an error")
	}
	if n := posts.Load(); n != 1 {
		t.Fatalf("POST /reviews sent %d times; a review must never be resent automatically", n)
	}
	if _, err := c.User(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
	if n := gets.Load(); n != 3 {
		t.Fatalf("GET sent %d times, want 3 (1 + 2 retries)", n)
	}
}

func TestPostIsRetriedWhenRateLimited(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if posts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":1,"object":"review","data":{}}`))
	}))
	defer srv.Close()
	c := New("t", "test")
	c.BaseURL = srv.URL
	if _, err := c.CreateReview(context.Background(), ReviewInput{AssignmentID: 1}); err != nil {
		t.Fatal(err)
	}
	if n := posts.Load(); n != 2 {
		t.Fatalf("POST sent %d times, want 2 (rate limited, then accepted)", n)
	}
}
