// 自测小工具：按 PHP authCode 口径为指定标识写入逻辑验证码并打印明文码。
// 用法: go run ./tools/probe -c config.yaml -id <key> [-code 1234]
package main

import (
	"flag"
	"fmt"
	"log"

	"go-buildadmin/internal/config"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/logiccaptcha"
)

func main() {
	cfgFile := flag.String("c", "config.yaml", "配置文件")
	id := flag.String("id", "", "验证码标识")
	code := flag.String("code", "", "指定验证码（留空随机4位）")
	flag.Parse()
	cfg, err := config.Load(*cfgFile)
	if err != nil {
		log.Fatal(err)
	}
	if err := db.Init(cfg.Database); err != nil {
		log.Fatal(err)
	}
	// 直接复用 Create（空 code 走随机；指定 code 需绕过随机——Create 第二参非空即用之）
	c, err := logiccaptcha.Create(*id, *code)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(c)
}
