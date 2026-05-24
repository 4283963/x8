package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"
)

type Server struct {
	storage   *Storage
	validator *Validator
	reporter  *Reporter
}

func main() {
	cfg := LoadConfig()

	storage, err := NewStorage(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer storage.Close()

	validator := NewValidator(storage)
	reporter := NewReporter(storage)

	srv := &Server{
		storage:   storage,
		validator: validator,
		reporter:  reporter,
	}

	go srv.runValidationLoop()
	go srv.runReportLoop()

	http.HandleFunc("/register", srv.handleRegister)
	http.HandleFunc("/reading", srv.handleReading)
	http.HandleFunc("/nodes", srv.handleGetNodes)
	http.HandleFunc("/badpoints", srv.handleGetBadPoints)
	http.HandleFunc("/report", srv.handleGetReport)
	http.HandleFunc("/reports", srv.handleGetReports)
	http.HandleFunc("/health", srv.handleHealth)

	addr := ":" + cfg.ListenPort
	log.Printf("weather-validator 启动，监听 %s", addr)
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatal(err)
	}
}

func (s *Server) runValidationLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		badPoints, err := s.validator.ValidateReadings()
		if err != nil {
			log.Printf("校验错误: %v", err)
			continue
		}
		if len(badPoints) > 0 {
			log.Printf("检测到 %d 个异常数据点", len(badPoints))
		}
	}
}

func (s *Server) runReportLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		content, err := s.reporter.GenerateHeatIslandReport()
		if err != nil {
			log.Printf("生成报告错误: %v", err)
			continue
		}
		id, err := s.reporter.SaveReport("heat_island", content)
		if err != nil {
			log.Printf("保存报告错误: %v", err)
			continue
		}
		log.Printf("报告已保存 #%d", id)
	}
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var n Node
	if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := s.storage.RegisterNode(&n); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	log.Printf("注册节点: %s (%s)", n.ID, n.Name)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleReading(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var r2 Reading
	if err := json.NewDecoder(r.Body).Decode(&r2); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if r2.RecordedAt.IsZero() {
		r2.RecordedAt = time.Now()
	}

	id, err := s.storage.InsertReading(&r2)
	if err != nil {
		if errors.Is(err, ErrValidation) {
			log.Printf("数据校验失败 (node=%s): %v", r2.NodeID, err)
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]int64{"id": id})
}

func (s *Server) handleGetNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.storage.GetAllNodes()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(nodes)
}

func (s *Server) handleGetBadPoints(w http.ResponseWriter, r *http.Request) {
	points, err := s.storage.GetBadPoints(100)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(points)
}

func (s *Server) handleGetReport(w http.ResponseWriter, r *http.Request) {
	content, err := s.reporter.GenerateHeatIslandReport()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(content))
}

func (s *Server) handleGetReports(w http.ResponseWriter, r *http.Request) {
	reports, err := s.storage.GetReports(20)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(reports)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
