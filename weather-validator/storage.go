package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"time"

	_ "github.com/lib/pq"
)

var ErrValidation = errors.New("数据校验失败")

type Storage struct {
	db *sql.DB
}

type Node struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	CreatedAt time.Time `json:"created_at"`
}

type Reading struct {
	ID          int64     `json:"id"`
	NodeID      string    `json:"node_id"`
	Temperature float64   `json:"temperature"`
	Humidity    float64   `json:"humidity"`
	WindSpeed   float64   `json:"wind_speed"`
	RecordedAt  time.Time `json:"recorded_at"`
}

type BadPoint struct {
	ID         int64     `json:"id"`
	ReadingID  int64     `json:"reading_id"`
	NodeID     string    `json:"node_id"`
	Metric     string    `json:"metric"`
	Deviation  float64   `json:"deviation"`
	GroupMean  float64   `json:"group_mean"`
	GroupStd   float64   `json:"group_std"`
	FlaggedAt  time.Time `json:"flagged_at"`
}

type Report struct {
	ID          int64     `json:"id"`
	ReportType  string    `json:"report_type"`
	Content     string    `json:"content"`
	GeneratedAt time.Time `json:"generated_at"`
}

func NewStorage(cfg *Config) (*Storage, error) {
	connStr := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName,
	)

	var db *sql.DB
	var err error
	for i := 0; i < 30; i++ {
		db, err = sql.Open("postgres", connStr)
		if err == nil {
			err = db.Ping()
			if err == nil {
				break
			}
		}
		log.Printf("等待数据库连接... (%d/30)", i+1)
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		return nil, fmt.Errorf("无法连接到数据库: %w", err)
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	log.Println("数据库连接成功")
	return &Storage{db: db}, nil
}

func (s *Storage) Close() error {
	return s.db.Close()
}

func (s *Storage) RegisterNode(n *Node) error {
	_, err := s.db.Exec(
		`INSERT INTO nodes (id, name, latitude, longitude)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (id) DO UPDATE SET
		   name = EXCLUDED.name,
		   latitude = EXCLUDED.latitude,
		   longitude = EXCLUDED.longitude`,
		n.ID, n.Name, n.Latitude, n.Longitude,
	)
	return err
}

func (s *Storage) GetAllNodes() ([]Node, error) {
	rows, err := s.db.Query("SELECT id, name, latitude, longitude, created_at FROM nodes ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var nodes []Node
	for rows.Next() {
		var n Node
		if err := rows.Scan(&n.ID, &n.Name, &n.Latitude, &n.Longitude, &n.CreatedAt); err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	return nodes, rows.Err()
}

func validateReading(r *Reading) error {
	if math.IsNaN(r.Temperature) || math.IsInf(r.Temperature, 0) {
		return fmt.Errorf("%w: temperature 无效: %v", ErrValidation, r.Temperature)
	}
	if r.Temperature < -50 || r.Temperature > 80 {
		return fmt.Errorf("%w: temperature 超出范围: %v", ErrValidation, r.Temperature)
	}
	if math.IsNaN(r.Humidity) || math.IsInf(r.Humidity, 0) {
		return fmt.Errorf("%w: humidity 无效: %v", ErrValidation, r.Humidity)
	}
	if r.Humidity < 0 || r.Humidity > 100 {
		return fmt.Errorf("%w: humidity 超出范围: %v", ErrValidation, r.Humidity)
	}
	if math.IsNaN(r.WindSpeed) || math.IsInf(r.WindSpeed, 0) {
		return fmt.Errorf("%w: wind_speed 无效: %v", ErrValidation, r.WindSpeed)
	}
	if r.WindSpeed < 0 || r.WindSpeed > 100 {
		return fmt.Errorf("%w: wind_speed 超出范围: %v", ErrValidation, r.WindSpeed)
	}
	return nil
}

func (s *Storage) InsertReading(r *Reading) (int64, error) {
	if err := validateReading(r); err != nil {
		return 0, fmt.Errorf("数据校验失败: %w", err)
	}

	var id int64
	err := s.db.QueryRow(
		`INSERT INTO readings (node_id, temperature, humidity, wind_speed, recorded_at)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id`,
		r.NodeID, r.Temperature, r.Humidity, r.WindSpeed, r.RecordedAt,
	).Scan(&id)
	return id, err
}

func (s *Storage) GetRecentReadings(window time.Duration) ([]Reading, error) {
	rows, err := s.db.Query(
		`SELECT id, node_id, temperature, humidity, wind_speed, recorded_at
		 FROM readings
		 WHERE recorded_at > NOW() - $1::interval
		 ORDER BY recorded_at DESC`,
		window.String(),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var readings []Reading
	for rows.Next() {
		var r Reading
		if err := rows.Scan(&r.ID, &r.NodeID, &r.Temperature, &r.Humidity, &r.WindSpeed, &r.RecordedAt); err != nil {
			return nil, err
		}
		readings = append(readings, r)
	}
	return readings, rows.Err()
}

func (s *Storage) IsDuplicateBadPoint(readingID int64, metric string, window time.Duration) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(*) FROM bad_points
		 WHERE reading_id = $1 AND metric = $2
		   AND flagged_at > NOW() - $3::interval`,
		readingID, metric, window.String(),
	).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Storage) InsertBadPoint(bp *BadPoint) error {
	_, err := s.db.Exec(
		`INSERT INTO bad_points (reading_id, node_id, metric, deviation, group_mean, group_std)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		bp.ReadingID, bp.NodeID, bp.Metric, bp.Deviation, bp.GroupMean, bp.GroupStd,
	)
	return err
}

func (s *Storage) GetBadPoints(limit int) ([]BadPoint, error) {
	rows, err := s.db.Query(
		`SELECT id, reading_id, node_id, metric, deviation, group_mean, group_std, flagged_at
		 FROM bad_points
		 ORDER BY flagged_at DESC
		 LIMIT $1`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []BadPoint
	for rows.Next() {
		var bp BadPoint
		if err := rows.Scan(&bp.ID, &bp.ReadingID, &bp.NodeID, &bp.Metric, &bp.Deviation, &bp.GroupMean, &bp.GroupStd, &bp.FlaggedAt); err != nil {
			return nil, err
		}
		points = append(points, bp)
	}
	return points, rows.Err()
}

func (s *Storage) InsertReport(reportType, content string) (int64, error) {
	var id int64
	err := s.db.QueryRow(
		`INSERT INTO reports (report_type, content) VALUES ($1, $2) RETURNING id`,
		reportType, content,
	).Scan(&id)
	return id, err
}

func (s *Storage) GetReports(limit int) ([]Report, error) {
	rows, err := s.db.Query(
		`SELECT id, report_type, content, generated_at
		 FROM reports
		 ORDER BY generated_at DESC
		 LIMIT $1`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reports []Report
	for rows.Next() {
		var r Report
		if err := rows.Scan(&r.ID, &r.ReportType, &r.Content, &r.GeneratedAt); err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}
	return reports, rows.Err()
}
