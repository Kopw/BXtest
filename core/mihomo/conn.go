package mihomo

import (
	"io"
	"net"

	"github.com/InazumaV/V2bX/common/counter"
	"github.com/juju/ratelimit"
	"github.com/metacubex/mihomo/common/buf"
	N "github.com/metacubex/mihomo/common/net"
	C "github.com/metacubex/mihomo/constant"
)

// userConn wraps the outbound side of a user's TCP connection (after mihomo's own
// statistics tracker): Write is the user's upload, Read the download.
//
// The byte accounting and the optional rate limit both live in the count functions
// handed out by UnwrapReader/UnwrapWriter, so mihomo's copy loop can still unwrap down
// to the raw connection (and splice) while every chunk is counted and, for limited
// users, paced by the token bucket.
type userConn struct {
	C.Conn
	storage *counter.TrafficStorage
	bucket  *ratelimit.Bucket // nil = unlimited
}

func newUserConn(conn C.Conn, storage *counter.TrafficStorage, bucket *ratelimit.Bucket) C.Conn {
	return &userConn{Conn: conn, storage: storage, bucket: bucket}
}

func (c *userConn) up(n int64) {
	if n <= 0 {
		return
	}
	c.storage.UpCounter.Add(n)
	if c.bucket != nil {
		c.bucket.Wait(n)
	}
}

func (c *userConn) down(n int64) {
	if n <= 0 {
		return
	}
	c.storage.DownCounter.Add(n)
	if c.bucket != nil {
		c.bucket.Wait(n)
	}
}

func (c *userConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.down(int64(n))
	return n, err
}

func (c *userConn) ReadBuffer(buffer *buf.Buffer) error {
	err := c.Conn.ReadBuffer(buffer)
	c.down(int64(buffer.Len()))
	return err
}

func (c *userConn) Write(b []byte) (int, error) {
	if c.bucket != nil {
		c.bucket.Wait(int64(len(b)))
	}
	n, err := c.Conn.Write(b)
	if n > 0 {
		c.storage.UpCounter.Add(int64(n))
	}
	return n, err
}

func (c *userConn) WriteBuffer(buffer *buf.Buffer) error {
	n := int64(buffer.Len())
	if c.bucket != nil {
		c.bucket.Wait(n)
	}
	err := c.Conn.WriteBuffer(buffer)
	if err == nil && n > 0 {
		c.storage.UpCounter.Add(n)
	}
	return err
}

func (c *userConn) UnwrapReader() (io.Reader, []N.CountFunc) {
	return c.Conn, []N.CountFunc{c.down}
}

func (c *userConn) UnwrapWriter() (io.Writer, []N.CountFunc) {
	return c.Conn, []N.CountFunc{c.up}
}

func (c *userConn) Upstream() any {
	return c.Conn
}

// userPacketConn counts a user's UDP session: WriteTo is upload, reads are download.
type userPacketConn struct {
	C.PacketConn
	storage *counter.TrafficStorage
}

func newUserPacketConn(pc C.PacketConn, storage *counter.TrafficStorage) C.PacketConn {
	return &userPacketConn{PacketConn: pc, storage: storage}
}

func (p *userPacketConn) ReadFrom(b []byte) (int, net.Addr, error) {
	n, addr, err := p.PacketConn.ReadFrom(b)
	if n > 0 {
		p.storage.DownCounter.Add(int64(n))
	}
	return n, addr, err
}

func (p *userPacketConn) WaitReadFrom() (data []byte, put func(), addr net.Addr, err error) {
	data, put, addr, err = p.PacketConn.WaitReadFrom()
	if len(data) > 0 {
		p.storage.DownCounter.Add(int64(len(data)))
	}
	return
}

func (p *userPacketConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	n, err := p.PacketConn.WriteTo(b, addr)
	if n > 0 {
		p.storage.UpCounter.Add(int64(n))
	}
	return n, err
}

func (p *userPacketConn) Upstream() any {
	return p.PacketConn
}
