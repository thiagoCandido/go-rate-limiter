package redisstore

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

type client struct {
	addr string
	mu   sync.Mutex
	conn net.Conn
	r    *bufio.Reader
	w    *bufio.Writer
}

func newClient(addr string) *client {
	return &client{addr: addr}
}

func (c *client) close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		err := c.conn.Close()
		c.conn = nil
		c.r = nil
		c.w = nil
		return err
	}
	return nil
}

func (c *client) ensureConn() error {
	if c.conn != nil {
		return nil
	}
	conn, err := net.DialTimeout("tcp", c.addr, 2*time.Second)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Time{}) // clear
	c.conn = conn
	c.r = bufio.NewReader(conn)
	c.w = bufio.NewWriter(conn)
	return nil
}

func (c *client) do(cmd ...string) (any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureConn(); err != nil {
		return nil, err
	}

	if err := writeArray(c.w, cmd); err != nil {
		_ = c.conn.Close()
		c.conn = nil
		return nil, err
	}
	if err := c.w.Flush(); err != nil {
		_ = c.conn.Close()
		c.conn = nil
		return nil, err
	}

	reply, err := readReply(c.r)
	if err != nil {
		_ = c.conn.Close()
		c.conn = nil
		return nil, err
	}
	return reply, nil
}

func writeArray(w *bufio.Writer, parts []string) error {
	if _, err := w.WriteString(fmt.Sprintf("*%d\r\n", len(parts))); err != nil {
		return err
	}
	for _, p := range parts {
		if _, err := w.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(p), p)); err != nil {
			return err
		}
	}
	return nil
}

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	return line, nil
}

func readReply(r *bufio.Reader) (any, error) {
	b, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	switch b {
	case '+': // simple string
		line, err := readLine(r)
		if err != nil {
			return nil, err
		}
		return line, nil
	case '-': // error
		line, err := readLine(r)
		if err != nil {
			return nil, err
		}
		return nil, errors.New(line)
	case ':': // integer
		line, err := readLine(r)
		if err != nil {
			return nil, err
		}
		i, err := strconv.ParseInt(line, 10, 64)
		if err != nil {
			return nil, err
		}
		return i, nil
	case '$': // bulk string
		line, err := readLine(r)
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(line)
		if err != nil {
			return nil, err
		}
		if n == -1 {
			return nil, nil
		}
		buf := make([]byte, n+2) // includes \r\n
		if _, err := r.Read(buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*': // array
		line, err := readLine(r)
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(line)
		if err != nil {
			return nil, err
		}
		if n == -1 {
			return nil, nil
		}
		arr := make([]any, 0, n)
		for i := 0; i < n; i++ {
			v, err := readReply(r)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		return arr, nil
	default:
		return nil, fmt.Errorf("unknown RESP prefix: %q", b)
	}
}
