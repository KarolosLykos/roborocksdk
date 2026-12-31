package roborocksdk

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Routine is a sequence of cleanings the user made in the Roborock app.
type Routine struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// Routines returns the routines of a device. They are kept in Roborock's cloud.
func (c *Client) Routines(ctx context.Context, account *Account, deviceID string) ([]Routine, error) {
	var routines []Routine
	err := c.signed(ctx, account, http.MethodGet, "/user/scene/device/"+url.PathEscape(deviceID), &routines)
	return routines, err
}

// RunRoutine starts a routine.
func (c *Client) RunRoutine(ctx context.Context, account *Account, id int64) error {
	return c.signed(ctx, account, http.MethodPost, "/user/scene/"+strconv.FormatInt(id, 10)+"/execute", nil)
}
