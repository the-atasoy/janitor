package main

import (
	"time"

	"github.com/robfig/cron/v3"
)

func newScheduler(expression string, sweep func()) (*cron.Cron, error) {
	scheduler := cron.New(cron.WithLocation(time.Local))
	if _, err := scheduler.AddFunc(expression, sweep); err != nil {
		return nil, err
	}
	return scheduler, nil
}
