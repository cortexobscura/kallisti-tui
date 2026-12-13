package session

import (
	"context"
	"errors"
	"io"
)

// browser builds have no live chat or attachment transport.
var errOffline = errors.New("unavailable in the offline demo")

func (*Session) Open(context.Context) (*Chat, error)                  { return nil, errOffline }
func (*Chat) Upload(context.Context, string, string) (Upload, error)  { return Upload{}, errOffline }
func (*Chat) Download(context.Context, Upload, string) error          { return errOffline }
func (*Chat) ReadAttachment(context.Context, Upload, io.Writer) error { return errOffline }
