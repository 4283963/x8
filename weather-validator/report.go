package main

import (
	"fmt"
	"strings"
	"time"
)

type Reporter struct {
	storage *Storage
}

func NewReporter(storage *Storage) *Reporter {
	return &Reporter{storage: storage}
}

func (r *Reporter) GenerateHeatIslandReport() (string, error) {
	nodes, err := r.storage.GetAllNodes()
	if err != nil {
		return "", err
	}

	readings, err := r.storage.GetRecentReadings(5 * time.Minute)
	if err != nil {
		return "", err
	}

	badPoints, err := r.storage.GetBadPoints(50)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	sb.WriteString("=== 小区热岛效应分析报告 ===\n\n")
	sb.WriteString(fmt.Sprintf("生成时间: %s\n", time.Now().Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("在线节点数: %d\n\n", len(nodes)))

	latestByNode := make(map[string]Reading)
	for _, reading := range readings {
		if existing, ok := latestByNode[reading.NodeID]; !ok || reading.RecordedAt.After(existing.RecordedAt) {
			latestByNode[reading.NodeID] = reading
		}
	}

	if len(latestByNode) > 0 {
		var temps []float64
		for _, rd := range latestByNode {
			temps = append(temps, rd.Temperature)
		}

		tMean := robustMean(temps)
		tStd := robustStd(temps, tMean)

		var tMin, tMax float64
		if len(temps) > 0 {
			tMin = temps[0]
			tMax = temps[0]
			for _, t := range temps {
				if t < tMin {
					tMin = t
				}
				if t > tMax {
					tMax = t
				}
			}
		}

		sb.WriteString("--- 温度分布 ---\n")
		sb.WriteString(fmt.Sprintf("  平均温度: %.2f°C\n", roundTo(tMean, 2)))
		sb.WriteString(fmt.Sprintf("  最低温度: %.2f°C\n", roundTo(tMin, 2)))
		sb.WriteString(fmt.Sprintf("  最高温度: %.2f°C\n", roundTo(tMax, 2)))
		sb.WriteString(fmt.Sprintf("  温差: %.2f°C\n", roundTo(tMax-tMin, 2)))
		sb.WriteString(fmt.Sprintf("  标准差: %.2f°C\n\n", roundTo(tStd, 2)))

		sb.WriteString("--- 各节点最新温度 ---\n")
		for _, node := range nodes {
			if rd, ok := latestByNode[node.ID]; ok {
				delta := rd.Temperature - tMean
				indicator := ""
				if delta > 2.0 {
					indicator = " 🔥 热岛"
				} else if delta < -2.0 {
					indicator = " 🌿 凉点"
				}
				sb.WriteString(fmt.Sprintf("  %s (%.6f, %.6f): %.2f°C (%+.2f°C)%s\n",
					node.Name, node.Latitude, node.Longitude,
					roundTo(rd.Temperature, 2), roundTo(delta, 2), indicator))
			}
		}
		sb.WriteString("\n")
	}

	sb.WriteString(fmt.Sprintf("--- 异常数据点 (近 %d 条) ---\n", len(badPoints)))
	if len(badPoints) == 0 {
		sb.WriteString("  暂无异常\n")
	} else {
		badCountByNode := make(map[string]int)
		for _, bp := range badPoints {
			badCountByNode[bp.NodeID]++
		}

		for _, bp := range badPoints {
			var nodeName string
			for _, n := range nodes {
				if n.ID == bp.NodeID {
					nodeName = n.Name
					break
				}
			}
			sb.WriteString(fmt.Sprintf("  %s [%s]: 偏差%.4f (均值=%.4f, 标准差=%.4f)\n",
				nodeName, bp.Metric, bp.Deviation, bp.GroupMean, bp.GroupStd))
		}

		sb.WriteString("\n  --- 问题节点统计 ---\n")
		for nodeID, count := range badCountByNode {
			var nodeName string
			for _, n := range nodes {
				if n.ID == nodeID {
					nodeName = n.Name
					break
				}
			}
			sb.WriteString(fmt.Sprintf("  %s: %d 次异常\n", nodeName, count))
		}
	}

	return sb.String(), nil
}

func (r *Reporter) SaveReport(reportType, content string) (int64, error) {
	return r.storage.InsertReport(reportType, content)
}
