package adapter

import (
	"context"
	"errors"
	"testing"
)

func TestDeliveryStatus(t *testing.T) {
	for _, tc := range []struct {
		id   int64
		err  error
		want string
	}{{1, nil, "sent"}, {0, nil, "unknown"}, {0, context.DeadlineExceeded, "unknown"}, {0, errors.New("api send_msg timeout"), "unknown"}, {0, errors.New("connection closed while waiting for api send_msg"), "unknown"}, {0, errors.New("api send_msg failed: permission denied"), "failed"}} {
		if got := DeliveryStatus(tc.id, tc.err); got != tc.want {
			t.Errorf("%v: %s", tc.err, got)
		}
	}
}
