package cdk

import (
	"crypto/rand"
	"math/big"
)

// 与前端 mock 期字符集一致：避开易混淆字符（0/O、1/I/L）
const alphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// Generate 生成 4×4 格式激活码，如 SDX4-K9TP-2M7Q-W3HZ
func Generate() (string, error) {
	code := make([]byte, 16)
	for i := range code {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		code[i] = alphabet[n.Int64()]
	}
	return string(code[0:4]) + "-" + string(code[4:8]) + "-" + string(code[8:12]) + "-" + string(code[12:16]), nil
}
