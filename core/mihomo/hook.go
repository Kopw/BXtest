package mihomo

import (
	"github.com/InazumaV/V2bX/common/format"
	"github.com/InazumaV/V2bX/limiter"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
	log "github.com/sirupsen/logrus"
)

var _ tunnel.ServerHook = (*Mihomo)(nil)

// AdmitTCP applies the node limiter (device/IP limit, speed limit, panel rules) to a
// new TCP connection and wraps it to count the user's traffic.
func (m *Mihomo) AdmitTCP(md *C.Metadata) (func(C.Conn) C.Conn, bool) {
	tag, user := md.InName, md.InUser
	if user == "" || !m.hasNode(tag) {
		return nil, true // not one of our node listeners
	}
	l, err := limiter.GetLimiter(tag)
	if err != nil {
		return nil, false
	}
	bucket, reject := l.CheckLimit(format.UserTag(tag, user), md.SrcIP.String(), true, true)
	if reject {
		log.WithField("tag", tag).Debugf("user %s limited by device or connection count", user)
		return nil, false
	}
	if dest := destination(md); l.CheckDomainRule(dest) {
		log.WithField("tag", tag).Debugf("user %s to %s rejected by panel rule", user, dest)
		return nil, false
	}
	storage := m.storage(tag, user)
	return func(conn C.Conn) C.Conn { return newUserConn(conn, storage, bucket) }, true
}

// AdmitUDP is AdmitTCP for a new UDP session; UDP is counted but not rate-limited and
// does not register the source as an online device, as before.
func (m *Mihomo) AdmitUDP(md *C.Metadata) (func(C.PacketConn) C.PacketConn, bool) {
	tag, user := md.InName, md.InUser
	if user == "" || !m.hasNode(tag) {
		return nil, true
	}
	l, err := limiter.GetLimiter(tag)
	if err != nil {
		return nil, false
	}
	if _, reject := l.CheckLimit(format.UserTag(tag, user), md.SrcIP.String(), false, false); reject {
		return nil, false
	}
	if dest := destination(md); l.CheckDomainRule(dest) {
		return nil, false
	}
	storage := m.storage(tag, user)
	return func(pc C.PacketConn) C.PacketConn { return newUserPacketConn(pc, storage) }, true
}

func destination(md *C.Metadata) string {
	if md.Host != "" {
		return md.Host
	}
	return md.DstIP.String()
}
