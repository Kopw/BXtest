package node

import (
	"strconv"
	"sync"
	"time"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/conf"
	vCore "github.com/InazumaV/V2bX/core"
	log "github.com/sirupsen/logrus"
)

const (
	retryMinWait = 5 * time.Second
	retryMaxWait = 60 * time.Second
)

// Node runs one controller per configured node. A controller that fails to
// start (for example because the panel is briefly unreachable during a hot
// reload) no longer stops the remaining nodes: it is retried in the background
// with backoff until it starts or the Node is closed.
type Node struct {
	mu          sync.Mutex
	startMu     sync.Mutex // serializes controller starts against the core
	controllers []*Controller
	started     []bool
	stop        chan struct{}
	wg          sync.WaitGroup
}

func New() *Node {
	return &Node{}
}

func (n *Node) Start(nodes []conf.NodeConfig, core vCore.Core) error {
	clients := make([]*panel.Client, len(nodes))
	for i := range nodes {
		p, err := panel.New(&nodes[i].ApiConfig)
		if err != nil {
			return err
		}
		clients[i] = p
	}
	n.mu.Lock()
	n.controllers = make([]*Controller, len(nodes))
	n.started = make([]bool, len(nodes))
	n.stop = make(chan struct{})
	n.mu.Unlock()
	for i := range nodes {
		c := NewController(core, clients[i], &nodes[i].Options)
		n.mu.Lock()
		n.controllers[i] = c
		n.mu.Unlock()
		if err := n.startOne(i, c); err != nil {
			logStartError(&nodes[i].ApiConfig, err, retryMinWait)
			n.wg.Add(1)
			go n.retry(i, c, &nodes[i].ApiConfig)
		}
	}
	return nil
}

func (n *Node) startOne(i int, c *Controller) error {
	n.startMu.Lock()
	defer n.startMu.Unlock()
	select {
	case <-n.stop:
		return nil
	default:
	}
	if err := c.Start(); err != nil {
		return err
	}
	n.mu.Lock()
	n.started[i] = true
	n.mu.Unlock()
	return nil
}

func (n *Node) retry(i int, c *Controller, api *conf.ApiConfig) {
	defer n.wg.Done()
	wait := retryMinWait
	for {
		select {
		case <-n.stop:
			return
		case <-time.After(wait):
		}
		err := n.startOne(i, c)
		if err == nil {
			select {
			case <-n.stop:
			default:
				log.WithField("node", nodeName(api)).Info("Node started after retry")
			}
			return
		}
		if wait *= 2; wait > retryMaxWait {
			wait = retryMaxWait
		}
		logStartError(api, err, wait)
	}
}

func (n *Node) Close() {
	n.mu.Lock()
	stop := n.stop
	n.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	n.wg.Wait()
	n.mu.Lock()
	defer n.mu.Unlock()
	for i, c := range n.controllers {
		if c == nil || !n.started[i] {
			continue
		}
		if err := c.Close(); err != nil {
			log.WithField("err", err).Error("Close node failed")
		}
	}
	n.controllers, n.started, n.stop = nil, nil, nil
}

func nodeName(api *conf.ApiConfig) string {
	return api.APIHost + "-" + api.NodeType + "-" + strconv.Itoa(api.NodeID)
}

func logStartError(api *conf.ApiConfig, err error, next time.Duration) {
	log.WithFields(log.Fields{
		"node":  nodeName(api),
		"err":   err,
		"retry": next.String(),
	}).Error("Start node failed, retrying")
}
