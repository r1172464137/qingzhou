package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	// The runtime image has no zoneinfo; embed it so TZ (e.g. Asia/Shanghai
	// in the compose files) applies to logs and notification times.
	_ "time/tzdata"

	"go-backend/internal/app"
	"go-backend/internal/config"
)

const usage = `青舟面板，直接运行就会启动，设置来自环境变量（见部署文档）。命令：

  enable-password-login  登录不了时使用：重新开启密码登录，并关闭人机验证
  --version              显示版本
  --help                 显示这份说明
`

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-V", "--version":
			fmt.Println("Qingzhou", config.Version)
		case "enable-password-login":
			enablePasswordLogin(config.FromEnv())
		case "-h", "--help", "help":
			fmt.Print(usage)
		default:
			fmt.Fprintf(os.Stderr, "没有「%s」这个命令\n\n%s", os.Args[1], usage)
			os.Exit(2)
		}
		return
	}
	cfg := config.FromEnv()
	generated, err := config.EnsureJWTSecret(&cfg)
	if err != nil {
		log.Fatalf("JWT_SECRET is empty and no secret could be stored: %v", err)
	}
	if generated {
		log.Printf("JWT_SECRET is empty; generated one and saved it next to the database")
	}
	log.Printf("starting Qingzhou %s on %s (db=%s)", config.Version, cfg.Addr, cfg.DBPath)

	a, err := app.New(cfg)
	if err != nil {
		log.Fatalf("failed to create app: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- a.Run()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("received signal %s, shutting down", sig)
	case runErr := <-errCh:
		if runErr != nil && !errors.Is(runErr, http.ErrServerClosed) {
			log.Fatalf("server stopped unexpectedly: %v", runErr)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.Shutdown(ctx); err != nil {
		log.Fatalf("shutdown failed: %v", err)
	}
}

// enablePasswordLogin lets an admin in again who is locked out, because
// password login is off and GitHub out of reach, or because the captcha has a
// wrong key or does not load:
// docker compose exec backend /app/paneld enable-password-login
func enablePasswordLogin(cfg config.Config) {
	database := cfg.DBType
	if cfg.DBType == "" || strings.EqualFold(cfg.DBType, "sqlite") {
		// Opening would create an empty one, and the panel's stays as it is.
		if path, err := filepath.Abs(cfg.DBPath); err == nil {
			cfg.DBPath = path
		}
		if _, err := os.Stat(cfg.DBPath); err != nil {
			fmt.Fprintf(os.Stderr, "找不到面板的数据库 %s，请在面板的工作目录运行，或带上面板的 DB_PATH\n", cfg.DBPath)
			os.Exit(1)
		}
		database = cfg.DBPath
	}
	r, err := app.OpenRepository(cfg)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer r.Close()
	captcha, err := r.GetConfigByName("captcha_enabled")
	if err != nil {
		log.Fatalf("read settings: %v", err)
	}
	for _, name := range []string{"admin_password_login_disabled", "captcha_enabled"} {
		if err := r.UpsertConfig(name, "false", time.Now().UnixMilli()); err != nil {
			log.Fatalf("enable password login: %v", err)
		}
	}
	fmt.Printf("已重新开启密码登录，现在可以在登录页用账号密码登录（数据库：%s）\n", database)
	if captcha != nil && captcha.Value == "true" {
		fmt.Println("人机验证已关闭，修正密钥后可以在 系统设置 里重新开启")
	}
}
