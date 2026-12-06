// gate/client 测试客户端：Ping 回环 / 登录-广播-退出 / 收 KickNtf、NotifyNtf
package main

import (
	logx "github.com/zhenhuasu/mgame/core/log"

	_ "github.com/davyxu/cellnet/codec/gogopb"
	_ "github.com/davyxu/cellnet/peer/gorillaws"
	_ "github.com/davyxu/cellnet/proc/gorillaws"
)

var log = logx.New("client")

func main() {
	run(parseFlags())
}
