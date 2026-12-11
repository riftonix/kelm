package main

import (
	kelm "kelm/internal/app"
	"kelm/internal/logger"
)

func main() {
	logger.Setup()
	kelm.Init()
}
