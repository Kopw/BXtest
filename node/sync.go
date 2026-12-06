package node

import (
	"context"
	"errors"
	"time"

	"github.com/InazumaV/V2bX/api/panel"
	log "github.com/sirupsen/logrus"
)

// runSync keeps the node in step with the panel through long-polling node syncs: every
// request carries the traffic and online IPs gathered since the last one and returns as soon
// as the panel changes (or after its wait), so user changes apply within seconds. It replaces
// the pull and push tasks; a panel without the sync endpoint falls back to them.
func (c *Controller) runSync(ctx context.Context) {
	defer close(c.syncDone)
	pending := map[int]panel.UserTraffic{} // traffic not yet accepted by the panel
	backoff := time.Duration(0)
	first := true
	for ctx.Err() == nil {
		traffic, _ := c.server.GetUserTrafficSlice(c.tag, true)
		for _, t := range traffic {
			p := pending[t.UID]
			p.UID, p.Upload, p.Download = t.UID, p.Upload+t.Upload, p.Download+t.Download
			pending[t.UID] = p
		}
		report := make([]panel.UserTraffic, 0, len(pending))
		for _, t := range pending {
			report = append(report, t)
		}
		// The first call answers at once so the alive counts and any change since start apply now.
		res, err := c.apiClient.Sync(ctx, report, c.onlineUsers(traffic), !first)
		if errors.Is(err, panel.ErrSyncUnsupported) {
			log.WithField("tag", c.tag).Info("Panel has no node sync, using the pull/push tasks")
			if len(report) > 0 {
				if err := c.apiClient.ReportUserTraffic(report); err != nil {
					log.WithField("tag", c.tag).WithError(err).Warn("Report pending traffic failed")
				}
			}
			c.startLegacyTasks()
			return
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			backoff = min(max(backoff*2, 5*time.Second), time.Minute)
			log.WithFields(log.Fields{"tag": c.tag, "err": err, "retry": backoff}).Warn("Node sync failed")
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			continue
		}
		backoff = 0
		first = false
		clear(pending)
		var users []panel.UserInfo
		if res.UsersChanged {
			users = res.Users
		}
		c.applyPanelState(res.Node, users, res.Alive)
	}
}

// startLegacyTasks starts the separate pull (config, users, alive) and push tasks.
func (c *Controller) startLegacyTasks() {
	c.legacyMu.Lock()
	defer c.legacyMu.Unlock()
	if c.nodeInfoMonitorPeriodic != nil {
		return
	}
	c.nodeInfoMonitorPeriodic = newTask(c.info.PullInterval, c.nodeInfoMonitor)
	c.userReportPeriodic = newTask(c.info.PushInterval, c.reportUserTrafficTask)
	_ = c.nodeInfoMonitorPeriodic.Start(false)
	_ = c.userReportPeriodic.Start(false)
}

// stopSync ends the sync loop (cancelling a pending long poll) and waits for it.
func (c *Controller) stopSync() {
	if c.syncCancel == nil {
		return
	}
	c.syncCancel()
	<-c.syncDone
	c.syncCancel = nil
}
