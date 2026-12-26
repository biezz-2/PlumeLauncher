package services

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestMapContentErrorClassifiesDownloadTimeoutsAsUpstream(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want ErrorCode
	}{
		{
			name: "wrapped deadline exceeded download",
			err:  fmt.Errorf("download iris-neoforge.jar: %w", context.DeadlineExceeded),
			want: ErrCodeUpstream,
		},
		{
			name: "http client timeout text",
			err:  errors.New("download sodium.jar: context deadline exceeded (Client.Timeout or context cancellation while reading body)"),
			want: ErrCodeUpstream,
		},
		{
			name: "context canceled",
			err:  fmt.Errorf("download mod.jar: %w", context.Canceled),
			want: ErrCodeCancelled,
		},
		{
			name: "sha512 mismatch",
			err:  errors.New("download mod.jar: sha512 mismatch: got aaa, want bbb"),
			want: ErrCodeIntegrity,
		},
		{
			name: "not found",
			err:  errors.New("content file not found"),
			want: ErrCodeNotFound,
		},
		{
			name: "validation fallback",
			err:  errors.New("select a world to manage datapacks"),
			want: ErrCodeValidation,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mapContentError(tt.err)
			var se *ServiceError
			if !errors.As(got, &se) {
				t.Fatalf("expected *ServiceError, got %T (%v)", got, got)
			}
			if se.Code != tt.want {
				t.Fatalf("mapContentError(%q) code = %q, want %q", tt.err, se.Code, tt.want)
			}
		})
	}
}
