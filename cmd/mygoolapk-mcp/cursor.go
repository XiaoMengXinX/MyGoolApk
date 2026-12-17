package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"

	"app/internal/backend"
)

// listPosition is where the next page of a list starts. Tools hand it to
// the client as an opaque cursor and read it back for the following page.
type listPosition struct {
	Page    int    `json:"p"`
	First   string `json:"f,omitempty"`
	Last    string `json:"l,omitempty"`
	Content string `json:"c,omitempty"`
}

func (p listPosition) cursor() backend.ListCursor {
	return backend.ListCursor{FirstItem: p.First, LastItem: p.Last}
}

func encodeCursor(p listPosition) string {
	data, _ := json.Marshal(p)
	return base64.RawURLEncoding.EncodeToString(data)
}

// decodeCursor reads a cursor of encodeCursor; "" is the first page.
func decodeCursor(s string) (listPosition, error) {
	if s == "" {
		return listPosition{Page: 1}, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(s)
	var p listPosition
	if err == nil {
		err = json.Unmarshal(data, &p)
	}
	if err != nil || p.Page < 1 {
		return listPosition{}, errors.New("cursor 无效，请使用上一次结果给出的 cursor")
	}
	return p, nil
}

// next is the position after a page loaded from p.
func (p listPosition) next(c backend.ListCursor, content string) listPosition {
	return listPosition{Page: p.Page + 1, First: c.FirstItem, Last: c.LastItem, Content: content}
}
