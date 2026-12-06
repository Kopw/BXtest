package panel

import (
	"context"
	"errors"
	"fmt"
	"time"

	"encoding/json/jsontext"
	"encoding/json/v2"
)

// syncWait is how long the panel may hold a node sync when nothing changed.
const syncWait = 45 * time.Second

// ErrSyncUnsupported means the panel has no node sync endpoint; use the legacy calls.
var ErrSyncUnsupported = errors.New("panel does not support node sync")

type syncRequest struct {
	ConfigTag string           `json:"config_tag"`
	UsersTag  string           `json:"users_tag"`
	Traffic   map[int][]int64  `json:"traffic,omitempty"`
	Alive     map[int][]string `json:"alive,omitempty"`
	Wait      int              `json:"wait"`
}

type syncResponse struct {
	ConfigTag string         `json:"config_tag"`
	UsersTag  string         `json:"users_tag"`
	Config    jsontext.Value `json:"config,omitempty"`
	Users     jsontext.Value `json:"users,omitempty"`
	Alive     map[int]int    `json:"alive"`
}

// SyncResult is what changed on the panel since the previous sync.
type SyncResult struct {
	Node         *NodeInfo  // nil when the node config is unchanged
	Users        []UserInfo // the full list when UsersChanged
	UsersChanged bool
	Alive        map[int]int
}

// Sync reports traffic and online IPs and fetches whatever changed in one request
// (replacing the config, user, push, alive and alivelist calls). With longPoll the panel
// holds the request until something changes or syncWait passes. ctx cancels it.
func (c *Client) Sync(ctx context.Context, traffic []UserTraffic, online map[int][]string, longPoll bool) (*SyncResult, error) {
	const path = "/api/v1/server/UniProxy/sync"
	req := syncRequest{ConfigTag: c.syncConfigTag, UsersTag: c.syncUsersTag}
	if longPoll {
		req.Wait = int(syncWait / time.Second)
	}
	if len(traffic) > 0 {
		req.Traffic = make(map[int][]int64, len(traffic))
		for _, t := range traffic {
			req.Traffic[t.UID] = []int64{t.Upload, t.Download}
		}
	}
	if len(online) > 0 {
		req.Alive = online
	}
	r, err := c.syncClient.R().SetContext(ctx).SetBody(req).ForceContentType("application/json").Post(path)
	if r != nil && r.StatusCode() == 404 {
		return nil, ErrSyncUnsupported
	}
	if err = c.checkResponse(r, path, err); err != nil {
		return nil, err
	}
	var resp syncResponse
	if err := json.Unmarshal(r.Body(), &resp); err != nil {
		return nil, fmt.Errorf("decode sync response: %w", err)
	}
	res := &SyncResult{Alive: resp.Alive}
	if res.Alive == nil {
		res.Alive = map[int]int{}
	}
	if len(resp.Config) > 0 {
		node, err := c.parseNodeInfo(resp.Config)
		if err != nil {
			return nil, err
		}
		res.Node = node
	}
	if len(resp.Users) > 0 {
		var body UserListBody
		if err := json.Unmarshal(resp.Users, &body); err != nil {
			return nil, fmt.Errorf("decode sync users: %w", err)
		}
		res.Users, res.UsersChanged = body.Users, true
	}
	// Only remember the tags once both parts decoded, so a bad answer is fetched again.
	c.syncConfigTag, c.syncUsersTag = resp.ConfigTag, resp.UsersTag
	return res, nil
}
