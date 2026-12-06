package node

import (
	"strconv"

	"github.com/InazumaV/V2bX/api/panel"
	log "github.com/sirupsen/logrus"
)

func (c *Controller) reportUserTrafficTask() (err error) {
	userTraffic, _ := c.server.GetUserTrafficSlice(c.tag, true)
	if len(userTraffic) > 0 {
		err = c.apiClient.ReportUserTraffic(userTraffic)
		if err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Info("Report user traffic failed")
		} else {
			log.WithField("tag", c.tag).Infof("Report %d users traffic", len(userTraffic))
			log.WithField("tag", c.tag).Debugf("User traffic: %+v", userTraffic)
		}
	}

	if data := c.onlineUsers(userTraffic); len(data) > 0 {
		if err = c.apiClient.ReportNodeOnlineUsers(&data); err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Info("Report online users failed")
		} else {
			log.WithField("tag", c.tag).Debugf("Online users: %+v", data)
		}
	}

	userTraffic = nil
	return nil
}

func compareUserList(old, new []panel.UserInfo) (deleted, added []panel.UserInfo) {
	oldMap := make(map[string]int)
	for i, user := range old {
		key := user.Uuid + strconv.Itoa(user.SpeedLimit)
		oldMap[key] = i
	}

	for _, user := range new {
		key := user.Uuid + strconv.Itoa(user.SpeedLimit)
		if _, exists := oldMap[key]; !exists {
			added = append(added, user)
		} else {
			delete(oldMap, key)
		}
	}

	for _, index := range oldMap {
		deleted = append(deleted, old[index])
	}

	return deleted, added
}

// onlineUsers returns {uid: [ip, ...]} of the users online on this node, leaving out users
// whose traffic in this report is below DeviceOnlineMinTraffic (so ping tests do not count).
func (c *Controller) onlineUsers(userTraffic []panel.UserTraffic) map[int][]string {
	onlineDevice, err := c.limiter.GetOnlineDevice()
	if err != nil {
		log.Print(err)
		return nil
	}
	if len(*onlineDevice) == 0 {
		return nil
	}
	nocount := make(map[int]struct{})
	for _, t := range userTraffic {
		if t.Upload+t.Download < c.Options.DeviceOnlineMinTraffic*1000 {
			nocount[t.UID] = struct{}{}
		}
	}
	data := make(map[int][]string)
	for _, online := range *onlineDevice {
		if _, skip := nocount[online.UID]; !skip {
			data[online.UID] = append(data[online.UID], online.IP)
		}
	}
	return data
}
