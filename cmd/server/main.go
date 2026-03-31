package main

import (
	"log"
	"os"

	"github.com/joho/godotenv"
	"github.com/wrj97/linglong-hub/internal/config"
	"github.com/wrj97/linglong-hub/internal/server"
)

func main() {
	// 加载 .env 文件
	if err := godotenv.Load(); err != nil {
		// .env 文件不存在时使用环境变量，不做错误处理
		// 只有在需要强制 .env 文件存在时才记录警告
		if os.IsNotExist(err) {
			log.Println("Warning: .env file not found, using environment variables")
		}
	}

	// 加载配置
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// 启动服务器
	s := server.New(cfg)
	if err := s.Run(); err != nil {
		log.Fatalf("Failed to run server: %v", err)
	}
}
