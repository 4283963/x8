package main

import (
	"math"
	"sort"
	"time"
)

const (
	DistanceThresholdKm = 0.3
	MinGroupSize        = 5

	MinStdTemperature = 0.15
	MinStdHumidity    = 1.0
	MinStdWindSpeed   = 0.3

	SigmaTemperature = 2.5
	SigmaHumidity    = 2.0
	SigmaWindSpeed   = 3.0

	MaxDeviationTemperature = 15.0
	MaxDeviationHumidity    = 30.0
	MaxDeviationWindSpeed   = 15.0

	ReadingWindow       = 2 * time.Minute
	BadPointDedupWindow = 5 * time.Minute
)

type Validator struct {
	storage *Storage
}

func NewValidator(storage *Storage) *Validator {
	return &Validator{storage: storage}
}

func haversine(lat1, lng1, lat2, lng2 float64) float64 {
	const R = 6371.0088
	lat1Rad := lat1 * math.Pi / 180
	lat2Rad := lat2 * math.Pi / 180
	dLat := (lat2 - lat1) * math.Pi / 180
	dLng := (lng2 - lng1) * math.Pi / 180
	sinDLat := math.Sin(dLat / 2)
	sinDLng := math.Sin(dLng / 2)
	a := sinDLat*sinDLat +
		math.Cos(lat1Rad)*math.Cos(lat2Rad)*sinDLng*sinDLng
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return R * c
}

type NodeGroup struct {
	Center  Node
	Members []Node
}

func (v *Validator) BuildGroups(nodes []Node) []NodeGroup {
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Latitude != nodes[j].Latitude {
			return nodes[i].Latitude < nodes[j].Latitude
		}
		return nodes[i].Longitude < nodes[j].Longitude
	})

	var groups []NodeGroup
	assigned := make(map[string]bool)

	for i, n := range nodes {
		if assigned[n.ID] {
			continue
		}

		var candidates []Node
		for j, other := range nodes {
			if i == j {
				continue
			}
			d := haversine(n.Latitude, n.Longitude, other.Latitude, other.Longitude)
			if d <= DistanceThresholdKm {
				candidates = append(candidates, other)
			}
		}

		group := NodeGroup{Center: n, Members: []Node{n}}
		assigned[n.ID] = true

		sort.Slice(candidates, func(a, b int) bool {
			da := haversine(n.Latitude, n.Longitude, candidates[a].Latitude, candidates[a].Longitude)
			db := haversine(n.Latitude, n.Longitude, candidates[b].Latitude, candidates[b].Longitude)
			return da < db
		})

		for _, c := range candidates {
			if !assigned[c.ID] {
				group.Members = append(group.Members, c)
				assigned[c.ID] = true
			}
		}

		groups = append(groups, group)
	}

	for _, g := range groups {
		if len(g.Members) >= MinGroupSize {
			continue
		}
		for _, other := range groups {
			if &g == &other || len(other.Members) < MinGroupSize {
				continue
			}
			allWithin := true
			for _, m := range g.Members {
				d := haversine(m.Latitude, m.Longitude, other.Center.Latitude, other.Center.Longitude)
				if d > DistanceThresholdKm*1.5 {
					allWithin = false
					break
				}
			}
			if allWithin {
				other.Members = append(other.Members, g.Members...)
				g.Members = nil
				break
			}
		}
	}

	var result []NodeGroup
	for _, g := range groups {
		if len(g.Members) > 0 {
			result = append(result, g)
		}
	}
	return result
}

func kahanSum(values []float64) float64 {
	var sum, c float64
	for _, v := range values {
		y := v - c
		t := sum + y
		c = (t - sum) - y
		sum = t
	}
	return sum
}

func robustMean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]float64, len(values))
	copy(sorted, values)
	sort.Float64s(sorted)

	trim := len(sorted) / 5
	trimmed := sorted[trim : len(sorted)-trim]
	if len(trimmed) == 0 {
		trimmed = sorted
	}

	return kahanSum(trimmed) / float64(len(trimmed))
}

func robustStd(values []float64, mean float64) float64 {
	if len(values) <= 1 {
		return 0
	}
	sorted := make([]float64, len(values))
	copy(sorted, values)
	sort.Float64s(sorted)

	trim := len(sorted) / 5
	trimmed := sorted[trim : len(sorted)-trim]
	if len(trimmed) <= 1 {
		trimmed = sorted
	}

	var sqSum, c float64
	for _, v := range trimmed {
		diff := v - mean
		sq := diff * diff
		y := sq - c
		t := sqSum + y
		c = (t - sqSum) - y
		sqSum = t
	}

	variance := sqSum / float64(len(trimmed)-1)
	return math.Sqrt(variance)
}

type metricConfig struct {
	name       string
	getVal     func(Reading) float64
	sigma      float64
	minStd     float64
	maxDev     float64
}

func getMetricConfigs() []metricConfig {
	return []metricConfig{
		{
			name:   "temperature",
			getVal: func(r Reading) float64 { return r.Temperature },
			sigma:  SigmaTemperature,
			minStd: MinStdTemperature,
			maxDev: MaxDeviationTemperature,
		},
		{
			name:   "humidity",
			getVal: func(r Reading) float64 { return r.Humidity },
			sigma:  SigmaHumidity,
			minStd: MinStdHumidity,
			maxDev: MaxDeviationHumidity,
		},
		{
			name:   "wind_speed",
			getVal: func(r Reading) float64 { return r.WindSpeed },
			sigma:  SigmaWindSpeed,
			minStd: MinStdWindSpeed,
			maxDev: MaxDeviationWindSpeed,
		},
	}
}

func (v *Validator) ValidateReadings() ([]BadPoint, error) {
	nodes, err := v.storage.GetAllNodes()
	if err != nil {
		return nil, err
	}
	if len(nodes) < MinGroupSize {
		return nil, nil
	}

	groups := v.BuildGroups(nodes)

	readings, err := v.storage.GetRecentReadings(ReadingWindow)
	if err != nil {
		return nil, err
	}

	var allBadPoints []BadPoint

	for _, group := range groups {
		if len(group.Members) < MinGroupSize {
			continue
		}

		memberIDs := make(map[string]bool)
		for _, m := range group.Members {
			memberIDs[m.ID] = true
		}

		latestByNode := make(map[string]Reading)
		for _, r := range readings {
			if memberIDs[r.NodeID] {
				if existing, ok := latestByNode[r.NodeID]; !ok || r.RecordedAt.After(existing.RecordedAt) {
					latestByNode[r.NodeID] = r
				}
			}
		}

		if len(latestByNode) < MinGroupSize {
			continue
		}

		for _, mc := range getMetricConfigs() {
			var values []float64
			var readingsList []Reading
			for _, r := range latestByNode {
				values = append(values, mc.getVal(r))
				readingsList = append(readingsList, r)
			}

			mean := robustMean(values)
			std := robustStd(values, mean)

			if std < mc.minStd {
				std = mc.minStd
			}

			for _, r := range readingsList {
				val := mc.getVal(r)
				deviation := math.Abs(val - mean)

				if deviation > mc.maxDev {
					sigma := deviation / std
					if sigma > mc.sigma {
						isDup, err := v.storage.IsDuplicateBadPoint(r.ID, mc.name, BadPointDedupWindow)
						if err != nil {
							return nil, err
						}
						if isDup {
							continue
						}

						bp := BadPoint{
							ReadingID: r.ID,
							NodeID:    r.NodeID,
							Metric:    mc.name,
							Deviation: roundTo(deviation, 4),
							GroupMean: roundTo(mean, 4),
							GroupStd:  roundTo(std, 4),
						}
						if err := v.storage.InsertBadPoint(&bp); err != nil {
							return nil, err
						}
						allBadPoints = append(allBadPoints, bp)
					}
				}
			}
		}
	}

	return allBadPoints, nil
}

func roundTo(val float64, decimals int) float64 {
	pow := math.Pow10(decimals)
	return math.Round(val*pow) / pow
}
