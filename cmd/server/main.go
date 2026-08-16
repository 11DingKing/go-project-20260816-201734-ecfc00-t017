package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"hualong-patrol/internal/conflict"
	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/httpapi"
	"hualong-patrol/internal/recovery"
	"hualong-patrol/internal/scheduler"
	"hualong-patrol/internal/store"
	"hualong-patrol/internal/worker"
)

type fileConfig struct {
	Server struct {
		Port                int `json:"port"`
		ReadTimeoutSeconds  int `json:"read_timeout_seconds"`
		WriteTimeoutSeconds int `json:"write_timeout_seconds"`
	} `json:"server"`
	Worker struct {
		InventoryScanIntervalSeconds  int `json:"inventory_scan_interval_seconds"`
		RetransmitIntervalSeconds     int `json:"retransmit_interval_seconds"`
		OfflineReviewThresholdMinutes int `json:"offline_review_threshold_minutes"`
		SignalReportSLAMinutes        int `json:"signal_report_sla_minutes"`
	} `json:"worker"`
}

func loadConfig(path string) fileConfig {
	cfg := fileConfig{}
	cfg.Server.Port = 51845
	cfg.Server.ReadTimeoutSeconds = 15
	cfg.Server.WriteTimeoutSeconds = 15
	cfg.Worker.InventoryScanIntervalSeconds = 30
	cfg.Worker.RetransmitIntervalSeconds = 10
	cfg.Worker.OfflineReviewThresholdMinutes = 120
	cfg.Worker.SignalReportSLAMinutes = 10
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 51845
	}
	return cfg
}

func seed(st *store.Store) {
	st.PutZone(&domain.Zone{ID: "zone-a", Name: "北坡管护片区", Online: true})
	st.PutZone(&domain.Zone{ID: "zone-b", Name: "南坡管护片区", Online: true})

	st.PutWatchtower(&domain.Watchtower{ID: "wt-a", Name: "北坡瞭望塔", ZoneID: "zone-a"})
	st.PutWatchtower(&domain.Watchtower{ID: "wt-b", Name: "南坡瞭望塔", ZoneID: "zone-b"})

	st.PutDepot(&domain.SupplyDepot{
		ID:         "depot-a",
		Name:       "北坡物资库",
		ZoneID:     "zone-a",
		Stock:      map[domain.SupplyItem]int{domain.ItemExtinguisher: 2, domain.ItemFuel: 20, domain.ItemRope: 5},
		SafetyLine: map[domain.SupplyItem]int{domain.ItemExtinguisher: 5, domain.ItemFuel: 10, domain.ItemRope: 3},
	})
	st.PutDepot(&domain.SupplyDepot{
		ID:         "depot-b",
		Name:       "南坡物资库",
		ZoneID:     "zone-b",
		Stock:      map[domain.SupplyItem]int{domain.ItemExtinguisher: 10, domain.ItemFuel: 15, domain.ItemRope: 6},
		SafetyLine: map[domain.SupplyItem]int{domain.ItemExtinguisher: 4, domain.ItemFuel: 8, domain.ItemRope: 3},
	})

	st.PutVehicle(&domain.Vehicle{ID: "veh-a", Label: "巡检车A", ZoneID: "zone-a"})
	st.PutVehicle(&domain.Vehicle{ID: "veh-b", Label: "巡检车B", ZoneID: "zone-b"})

	r1 := &domain.Ranger{ID: "rgr-1", Name: "张林", ZoneID: "zone-a"}
	r2 := &domain.Ranger{ID: "rgr-2", Name: "李森", ZoneID: "zone-a"}
	r3 := &domain.Ranger{ID: "rgr-3", Name: "王护", ZoneID: "zone-b"}
	r4 := &domain.Ranger{ID: "rgr-4", Name: "赵绿", ZoneID: "zone-b"}
	st.PutRanger(r1)
	st.PutRanger(r2)
	st.PutRanger(r3)
	st.PutRanger(r4)

	st.PutTeam(&domain.PatrolTeam{ID: "team-a", ZoneID: "zone-a", Members: []domain.Ranger{*r1, *r2}})
	st.PutTeam(&domain.PatrolTeam{ID: "team-b", ZoneID: "zone-b", Members: []domain.Ranger{*r3, *r4}})
}

func main() {
	cfgPath := flag.String("config", "config.json", "path to config file")
	flag.Parse()
	cfg := loadConfig(*cfgPath)

	st := store.New("patrol-state.json")
	if len(st.ListZones()) == 0 {
		seed(st)
	}

	lm := conflict.NewLockManager(conflict.LoggingNotifier{})
	reviewThreshold := time.Duration(cfg.Worker.OfflineReviewThresholdMinutes) * time.Minute
	mgr := recovery.NewManager(st, reviewThreshold)
	sched := scheduler.New(st, lm)
	w := worker.New(st, mgr, worker.Config{
		InventoryScanInterval: time.Duration(cfg.Worker.InventoryScanIntervalSeconds) * time.Second,
		RetransmitInterval:    time.Duration(cfg.Worker.RetransmitIntervalSeconds) * time.Second,
	})

	srv := httpapi.New(st, sched, mgr, httpapi.Config{
		Port:            cfg.Server.Port,
		ReadTimeout:     time.Duration(cfg.Server.ReadTimeoutSeconds) * time.Second,
		WriteTimeout:    time.Duration(cfg.Server.WriteTimeoutSeconds) * time.Second,
		SignalReportSLA: time.Duration(cfg.Worker.SignalReportSLAMinutes) * time.Minute,
	})

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	go w.Run(ctx)

	httpSrv := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:      srv.Handler(),
		ReadTimeout:  time.Duration(cfg.Server.ReadTimeoutSeconds) * time.Second,
		WriteTimeout: time.Duration(cfg.Server.WriteTimeoutSeconds) * time.Second,
	}
	log.Printf("hualong-patrol listening on %s", httpSrv.Addr)
	go func() {
		<-ctx.Done()
		shCtx, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		_ = httpSrv.Shutdown(shCtx)
	}()
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
	_ = st.Persist()
}
