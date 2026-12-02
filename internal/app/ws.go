package app

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// wsConn 是一个最小实现的 WebSocket 连接（RFC 6455），只支持服务端需要的功能。
type wsConn struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
}

func upgradeWS(w http.ResponseWriter, r *http.Request) (*wsConn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("不是 WebSocket 请求")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		return nil, errors.New("缺少 Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("当前连接不支持升级")
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := conn.Write([]byte(resp)); err != nil {
		conn.Close()
		return nil, err
	}
	return &wsConn{conn: conn, br: brw.Reader}, nil
}

const maxFrame = 1 << 20

func (c *wsConn) WriteFrame(op byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	n := len(payload)
	hdr := make([]byte, 0, 10)
	hdr = append(hdr, 0x80|op)
	switch {
	case n < 126:
		hdr = append(hdr, byte(n))
	case n <= 0xffff:
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 127, 0, 0, 0, 0, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	if _, err := c.conn.Write(hdr); err != nil {
		return err
	}
	if n > 0 {
		if _, err := c.conn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func (c *wsConn) ReadMessage() ([]byte, error) {
	var buf []byte
	for {
		var h [2]byte
		if _, err := io.ReadFull(c.br, h[:]); err != nil {
			return nil, err
		}
		fin := h[0]&0x80 != 0
		op := h[0] & 0x0f
		masked := h[1]&0x80 != 0
		ln := int(h[1] & 0x7f)
		if ln == 126 {
			var ext [2]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			ln = int(binary.BigEndian.Uint16(ext[:]))
		} else if ln == 127 {
			var ext [8]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			v := binary.BigEndian.Uint64(ext[:])
			if v > maxFrame {
				return nil, errors.New("帧太大")
			}
			ln = int(v)
		}
		if ln > maxFrame {
			return nil, errors.New("帧太大")
		}
		var key [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, key[:]); err != nil {
				return nil, err
			}
		}
		data := make([]byte, ln)
		if ln > 0 {
			if _, err := io.ReadFull(c.br, data); err != nil {
				return nil, err
			}
			if masked {
				for i := range data {
					data[i] ^= key[i%4]
				}
			}
		}
		switch op {
		case 0x8:
			_ = c.WriteFrame(0x8, nil)
			return nil, io.EOF
		case 0x9:
			_ = c.WriteFrame(0xA, data)
			continue
		case 0xA:
			continue
		case 0x0, 0x1, 0x2:
			buf = append(buf, data...)
			if len(buf) > maxFrame {
				return nil, errors.New("消息太大")
			}
			if fin {
				return buf, nil
			}
		default:
			return nil, errors.New("未知帧类型")
		}
	}
}
