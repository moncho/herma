package webhook

import (
	"errors"
	"net/http"
)

var ErrTimeout = errors.New("partner timeout")

type Event struct {
	Tenant, ID, Payload string
	Replay              int
}

func Dispatch(e Event, send func(http.Header, string) error) error {
	err := send(make(http.Header), e.Payload)
	if errors.Is(err, ErrTimeout) {
		return send(make(http.Header), e.Payload)
	}
	return err
}
