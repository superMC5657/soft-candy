package mail

import (
	"context"
	"fmt"
)

// ConsoleSender 本地联调用：邮件内容打印到控制台
type ConsoleSender struct{}

func (c *ConsoleSender) Name() string { return "console" }

func (c *ConsoleSender) Send(_ context.Context, to, subject, body string) error {
	fmt.Printf("[mail:console] to=%s subject=%q\n%s\n---\n", to, subject, body)
	return nil
}
