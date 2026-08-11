// totcp 是开发辅助工具：打印指定 TOTP 密钥当前的 6 位动态码。
// 用法：go run ./scripts/totcp <BASE32_SECRET>
// 用于本地用 curl 登录管理后台（浏览器里则用绑定器 App）。
package main

import (
	"fmt"
	"os"
	"time"

	"software-seller-web/internal/auth"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "用法: totcp <BASE32_SECRET>")
		os.Exit(1)
	}
	code, err := auth.TOTPCode(os.Args[1], time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "密钥不是合法 Base32:", err)
		os.Exit(1)
	}
	fmt.Println(code)
}
