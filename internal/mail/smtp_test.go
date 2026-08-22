package mail

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestBuildMessage(t *testing.T) {
	msg := string(buildMessage("shop@example.com", "buyer@example.com", "【软糖铺】您的激活码", "激活码：ABCD-EFGH-JKMN-PQRS"))

	if !strings.Contains(msg, "From: shop@example.com\r\n") ||
		!strings.Contains(msg, "To: buyer@example.com\r\n") {
		t.Fatalf("missing From/To headers: %q", msg)
	}
	// 中文 Subject 必须编码为 RFC 2047（=?UTF-8?q?...?=），原始中文不应裸出现在主题行。
	if !strings.Contains(msg, "Subject: =?UTF-8?q?") {
		t.Fatalf("subject not RFC 2047 encoded: %q", msg)
	}
	if strings.Contains(msg, "Subject: 【") {
		t.Fatalf("raw CJK subject leaked: %q", msg)
	}
	if !strings.Contains(msg, "MIME-Version: 1.0\r\n") ||
		!strings.Contains(msg, "Content-Type: text/plain; charset=UTF-8\r\n") {
		t.Fatalf("missing MIME headers: %q", msg)
	}
	if !strings.HasSuffix(msg, "\r\n激活码：ABCD-EFGH-JKMN-PQRS") {
		t.Fatalf("body not intact after blank line: %q", msg)
	}
}

// TestSMTPSenderDeliversConversation 用最小假 SMTP 服务器验证完整明文对话
// （EHLO/AUTH/MAIL/RCPT/DATA/QUIT）与提交的报文内容。STARTTLS 分支由真实实测覆盖
// （假服务器不宣告该扩展，代码走明文路径）。
func TestSMTPSenderDeliversConversation(t *testing.T) {
	addr, received := startFakeSMTPServer(t)

	host, port, _ := net.SplitHostPort(addr)
	sender := &SMTPSender{Host: host, Port: port, User: "shop@example.com", Pass: "auth-code", From: "shop@example.com"}
	if err := sender.Send(context.Background(), "buyer@example.com", "【软糖铺】测试", "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}

	select {
	case msg := <-received:
		if !strings.Contains(msg, "From: shop@example.com") ||
			!strings.Contains(msg, "To: buyer@example.com") ||
			!strings.Contains(msg, "Subject: =?UTF-8?q?") ||
			!strings.Contains(msg, "hello") {
			t.Fatalf("unexpected delivered message: %q", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no message delivered within timeout")
	}
}

// TestSMTPSenderQuitFailureAfterDataAccepted 验证：DATA 已被服务端接受（250）后
// 连接异常断开（QUIT 得不到 221）不算发送失败——Send 必须返回 nil，
// 否则调用方（支付回调发卡）重试会对同一订单重复发信。
func TestSMTPSenderQuitFailureAfterDataAccepted(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	received := make(chan string, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		writeLine(conn, "220 fake.local ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				writeLine(conn, "250-fake.local")
				writeLine(conn, "250 AUTH PLAIN")
			case strings.HasPrefix(cmd, "AUTH"):
				writeLine(conn, "235 ok")
			case strings.HasPrefix(cmd, "MAIL"), strings.HasPrefix(cmd, "RCPT"):
				writeLine(conn, "250 ok")
			case strings.HasPrefix(cmd, "DATA"):
				writeLine(conn, "354 go ahead")
				var data strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" || l == ".\n" {
						break
					}
					data.WriteString(l)
				}
				writeLine(conn, "250 accepted") // 报文已接受
				received <- data.String()
				return // 直接断开，不回应后续 QUIT
			default:
				writeLine(conn, "250 ok")
			}
		}
	}()

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	sender := &SMTPSender{Host: host, Port: port, User: "shop@example.com", Pass: "auth-code", From: "shop@example.com"}
	if err := sender.Send(context.Background(), "buyer@example.com", "测试", "hello"); err != nil {
		t.Fatalf("Send should not fail after DATA was accepted: %v", err)
	}
	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("no message delivered within timeout")
	}
}

// startFakeSMTPServer 起一个最小明文 SMTP 服务器，接受一轮对话并把 DATA 内容发到通道。
func startFakeSMTPServer(t *testing.T) (addr string, received chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	received = make(chan string, 1)

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		writeLine(conn, "220 fake.local ESMTP")
		var data strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				writeLine(conn, "250-fake.local")
				writeLine(conn, "250 AUTH PLAIN")
			case strings.HasPrefix(cmd, "AUTH"):
				writeLine(conn, "235 ok")
			case strings.HasPrefix(cmd, "MAIL"), strings.HasPrefix(cmd, "RCPT"):
				writeLine(conn, "250 ok")
			case strings.HasPrefix(cmd, "DATA"):
				writeLine(conn, "354 go ahead")
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" || l == ".\n" {
						break
					}
					data.WriteString(l)
				}
				writeLine(conn, "250 accepted")
				received <- data.String()
			case strings.HasPrefix(cmd, "QUIT"):
				writeLine(conn, "221 bye")
				return
			default:
				writeLine(conn, "250 ok")
			}
		}
	}()
	return ln.Addr().String(), received
}

func writeLine(conn net.Conn, line string) {
	_, _ = conn.Write([]byte(line + "\r\n"))
}
