package panel

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/InazumaV/V2bX/conf"
	"github.com/go-resty/resty/v2"
)

// Panel is the interface for different panel's api.

type Client struct {
	client           *resty.Client
	APIHost          string
	APISendIP        string
	Token            string
	NodeType         string
	NodeId           int
	nodeEtag         string
	syncClient       *resty.Client // long-poll node sync, own timeout
	syncConfigTag    string
	syncUsersTag     string
	userEtag         string
	responseBodyHash string
	UserList         *UserListBody
	AliveMap         *AliveMap
}

// ResetCache drops the cached ETags so the next calls fetch the full node info and user
// list; a controller (re)start needs both even if the panel has not changed.
func (c *Client) ResetCache() {
	c.nodeEtag = ""
	c.userEtag = ""
	c.syncConfigTag = ""
	c.syncUsersTag = ""
	c.responseBodyHash = ""
}

func New(c *conf.ApiConfig) (*Client, error) {
	var client *resty.Client
	if c.APISendIP != "" {
		client = resty.NewWithLocalAddr(&net.TCPAddr{
			IP: net.ParseIP(c.APISendIP),
		})
	} else {	
		client = resty.New()
	}
	client.SetRetryCount(3)
	// Space the retries out: back-to-back retries within ~100ms all fail together on a brief network hiccup.
	client.SetRetryWaitTime(time.Second)
	client.SetRetryMaxWaitTime(10 * time.Second)
	if c.Timeout > 0 {
		client.SetTimeout(time.Duration(c.Timeout) * time.Second)
	} else {
		client.SetTimeout(5 * time.Second)
	}
	client.OnError(func(req *resty.Request, err error) {
		var v *resty.ResponseError
		if errors.As(err, &v) {
			// v.Response contains the last response from the server
			// v.Err contains the original error
			logrus.Error(v.Err)
		}
	})
	client.SetBaseURL(c.APIHost)
	// Check node type
	c.NodeType = strings.ToLower(c.NodeType)
	switch c.NodeType {
	case "v2ray":
		c.NodeType = "vmess"
	case
		"vmess",
		"trojan",
		"shadowsocks",
		"hysteria",
		"hysteria2",
		"tuic",
		"anytls",
		"vless":
	default:
		return nil, fmt.Errorf("unsupported Node type: %s", c.NodeType)
	}
	// set params
	params := map[string]string{
		"node_type": c.NodeType,
		"node_id":   strconv.Itoa(c.NodeID),
		"token":     c.Key,
	}
	client.SetQueryParams(params)
	// Node sync long-polls for up to syncWait, so it gets its own client with a longer
	// timeout and no automatic retries (the controller retries with backoff).
	var syncClient *resty.Client
	if c.APISendIP != "" {
		syncClient = resty.NewWithLocalAddr(&net.TCPAddr{IP: net.ParseIP(c.APISendIP)})
	} else {
		syncClient = resty.New()
	}
	syncClient.SetTimeout(syncWait + 30*time.Second)
	syncClient.SetBaseURL(c.APIHost)
	syncClient.SetQueryParams(params)
	return &Client{
		client:     client,
		syncClient: syncClient,
		Token:     c.Key,
		APIHost:   c.APIHost,
		APISendIP: c.APISendIP,
		NodeType:  c.NodeType,
		NodeId:    c.NodeID,
		UserList:  &UserListBody{},
		AliveMap:  &AliveMap{},
	}, nil
}
