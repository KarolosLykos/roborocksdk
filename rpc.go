package roborocksdk

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"
)

// Data points that carry requests and responses.
const (
	dpsRequest  = "101"
	dpsResponse = "102"
)

// Request IDs must fit in 16 bits, as that is all a map response has room for.
const (
	minRequestID = 10000
	maxRequestID = 32767
)

// security tells the vacuum who a map is for and which key to encrypt it with.
type security struct {
	Endpoint string `json:"endpoint"`
	Nonce    string `json:"nonce"`
}

func encodeRequest(id int, method string, params any, sec *security) ([]byte, error) {
	if params == nil {
		params = []any{}
	}
	request, err := json.Marshal(struct {
		ID       int       `json:"id"`
		Method   string    `json:"method"`
		Params   any       `json:"params"`
		Security *security `json:"security,omitempty"`
	}{id, method, params, sec})
	if err != nil {
		return nil, err
	}
	// The request is JSON inside a JSON string.
	return json.Marshal(struct {
		DPS       map[string]string `json:"dps"`
		Timestamp int64             `json:"t"`
	}{map[string]string{dpsRequest: string(request)}, time.Now().Unix()})
}

type response struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

// decodeResponse returns false for messages that aren't responses, such as
// the state changes vacuums push.
func decodeResponse(payload []byte) (response, bool) {
	var message struct {
		DPS map[string]json.RawMessage `json:"dps"`
	}
	if json.Unmarshal(payload, &message) != nil {
		return response{}, false
	}
	// The response is normally JSON inside a JSON string.
	inner := []byte(message.DPS[dpsResponse])
	var text string
	if json.Unmarshal(inner, &text) == nil {
		inner = []byte(text)
	}
	var r response
	if json.Unmarshal(inner, &r) != nil || r.ID == 0 {
		return response{}, false
	}
	return r, true
}

// value returns the result of the call to method.
func (r response) value(method string) (json.RawMessage, error) {
	if len(r.Error) > 0 && string(r.Error) != "null" {
		e := struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}{}
		if json.Unmarshal(r.Error, &e) != nil || e.Message == "" {
			e.Message = string(r.Error)
		}
		return nil, &DeviceError{Method: method, Code: e.Code, Message: e.Message}
	}
	if string(r.Result) == `"unknown_method"` {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedMethod, method)
	}
	if len(r.Result) == 0 {
		return nil, fmt.Errorf("roborocksdk: %s: response has no result", method)
	}
	return r.Result, nil
}

// calls matches responses to the requests that are waiting for them.
type calls struct {
	mu      sync.Mutex
	lastID  int
	waiting map[int]*call
}

type call struct {
	id     int
	method string
	isMap  bool // the result arrives as a separate, binary message
	result chan result
}

type result struct {
	data []byte
	err  error
}

func newCalls() *calls {
	return &calls{
		lastID:  minRequestID + rand.IntN(maxRequestID-minRequestID),
		waiting: make(map[int]*call),
	}
}

func (c *calls) start(method string, isMap bool) *call {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastID++
	if c.lastID > maxRequestID {
		c.lastID = minRequestID
	}
	call := &call{id: c.lastID, method: method, isMap: isMap, result: make(chan result, 1)}
	c.waiting[call.id] = call
	return call
}

// abandon must be called when no longer waiting for a call.
func (c *calls) abandon(call *call) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.waiting[call.id] == call {
		delete(c.waiting, call.id)
	}
}

func (c *calls) handleResponse(payload []byte) {
	r, ok := decodeResponse(payload)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	call := c.waiting[r.ID]
	if call == nil {
		return
	}
	data, err := r.value(call.method)
	if call.isMap && err == nil {
		return // just an acknowledgement
	}
	delete(c.waiting, r.ID)
	call.result <- result{data, err}
}

func (c *calls) handleMap(id int, data []byte, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if call := c.waiting[id]; call != nil && call.isMap {
		delete(c.waiting, id)
		call.result <- result{data, err}
	}
}
