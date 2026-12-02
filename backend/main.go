package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"time"

	_ "github.com/lib/pq"
)

type Region struct {
	ID           int     `json:"id"`
	Code         string  `json:"code"`
	Name         string  `json:"name"`
	SolarCapMW   float64 `json:"solar_cap_mw"`
	WindCapMW    float64 `json:"wind_cap_mw"`
	HydroCapMW   float64 `json:"hydro_cap_mw"`
	PeakDemandMW float64 `json:"peak_demand_mw"`
	BatteryMW    float64 `json:"battery_mw"`
	BatteryMWh   float64 `json:"battery_mwh"`
	ThermalCapMW float64 `json:"thermal_cap_mw"`
}

type Point struct {
	Time        time.Time `json:"time"`
	DemandMW    float64   `json:"demand_mw"`
	SolarMW     float64   `json:"solar_mw"`
	WindMW      float64   `json:"wind_mw"`
	HydroMW     float64   `json:"hydro_mw"`
	RenewableMW float64   `json:"renewable_mw"`
	NetLoadMW   float64   `json:"net_load_mw"`
}

type Step struct {
	Time        time.Time `json:"time"`
	NetLoadMW   float64   `json:"net_load_mw"`
	BatteryMW   float64   `json:"battery_mw"` // + discharge, - charge
	ThermalMW   float64   `json:"thermal_mw"`
	CurtailedMW float64   `json:"curtailed_mw"`
	UnservedMW  float64   `json:"unserved_mw"`
	SoCMWh      float64   `json:"soc_mwh"`
	Action      string    `json:"action"`
}

type Summary struct {
	ThermalMWh     float64 `json:"thermal_mwh"`
	CurtailedMWh   float64 `json:"curtailed_mwh"`
	UnservedMWh    float64 `json:"unserved_mwh"`
	RenewableShare float64 `json:"renewable_share"`
	PeakNetLoadMW  float64 `json:"peak_net_load_mw"`
}

var db *sql.DB

func main() {
	url := os.Getenv("DATABASE_URL")
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	var err error
	db, err = sql.Open("postgres", url)
	if err != nil {
		log.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		if err = db.Ping(); err == nil {
			break
		}
		log.Println("waiting for database...")
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/v1/regions", listRegions)
	mux.HandleFunc("GET /api/v1/grid/overview", overview)
	mux.HandleFunc("GET /api/v1/forecast", forecastHandler)
	mux.HandleFunc("POST /api/v1/readings", ingestReading)
	mux.HandleFunc("POST /api/v1/balancing/plans", createPlan)
	mux.HandleFunc("GET /api/v1/balancing/plans", listPlans)
	mux.HandleFunc("GET /api/v1/knowledge-graph", knowledgeGraphHandler)

	log.Println("listening on :" + port)
	log.Fatal(http.ListenAndServe(":"+port, cors(mux)))
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

const regionCols = `id, code, name, solar_cap_mw, wind_cap_mw, hydro_cap_mw, peak_demand_mw, battery_mw, battery_mwh, thermal_cap_mw`

func scanRegion(s interface{ Scan(...any) error }) (Region, error) {
	var r Region
	err := s.Scan(&r.ID, &r.Code, &r.Name, &r.SolarCapMW, &r.WindCapMW, &r.HydroCapMW, &r.PeakDemandMW, &r.BatteryMW, &r.BatteryMWh, &r.ThermalCapMW)
	return r, err
}

func getRegion(ctx context.Context, id int) (Region, error) {
	return scanRegion(db.QueryRowContext(ctx, `SELECT `+regionCols+` FROM regions WHERE id=$1`, id))
}

func listRegions(w http.ResponseWriter, r *http.Request) {
	rows, err := db.QueryContext(r.Context(), `SELECT `+regionCols+` FROM regions ORDER BY name`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []Region{}
	for rows.Next() {
		reg, err := scanRegion(rows)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		out = append(out, reg)
	}
	writeJSON(w, 200, out)
}

func overview(w http.ResponseWriter, r *http.Request) {
	rows, err := db.QueryContext(r.Context(), `
		SELECT DISTINCT ON (g.region_id) g.region_id, r.code, r.name, g.ts, g.demand_mw,
		       g.solar_mw, g.wind_mw, g.hydro_mw, r.battery_mw, r.thermal_cap_mw,
		       g.file_path, g.scanner
		FROM readings g JOIN regions r ON r.id = g.region_id
		ORDER BY g.region_id, g.ts DESC`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	type Row struct {
		RegionID       int       `json:"region_id"`
		Code           string    `json:"code"`
		Name           string    `json:"name"`
		Time           time.Time `json:"time"`
		DemandMW       float64   `json:"demand_mw"`
		SolarMW        float64   `json:"solar_mw"`
		WindMW         float64   `json:"wind_mw"`
		HydroMW        float64   `json:"hydro_mw"`
		RenewableShare float64   `json:"renewable_share"`
		Status         string    `json:"status"`
		FilePath       *string   `json:"file_path"`
		Scanner        *string   `json:"scanner"`
	}
	out := []Row{}
	for rows.Next() {
		var x Row
		var bat, th float64
		if err := rows.Scan(&x.RegionID, &x.Code, &x.Name, &x.Time, &x.DemandMW, &x.SolarMW, &x.WindMW, &x.HydroMW, &bat, &th, &x.FilePath, &x.Scanner); err != nil {
			fail(w, 500, err.Error())
			return
		}
		ren := x.SolarMW + x.WindMW + x.HydroMW
		x.RenewableShare = math.Min(1, ren/x.DemandMW)
		net := x.DemandMW - ren
		switch {
		case net < 0:
			x.Status = "surplus"
		case net > th+bat:
			x.Status = "stressed"
		default:
			x.Status = "balanced"
		}
		out = append(out, x)
	}
	writeJSON(w, 200, out)
}

// forecast: hour-of-day profile (IST) averaged over the last 7 days, scaled by the
// recent-24h vs 7-day demand trend. Deliberately simple and replaceable by an ML service.
func forecast(ctx context.Context, regionID, hours int) ([]Point, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT EXTRACT(HOUR FROM ts AT TIME ZONE 'Asia/Kolkata')::int,
		       AVG(demand_mw), AVG(solar_mw), AVG(wind_mw), AVG(hydro_mw)
		FROM readings WHERE region_id=$1 AND ts > now() - interval '7 days'
		GROUP BY 1`, regionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prof := map[int][4]float64{}
	for rows.Next() {
		var h int
		var d, s, wi, hy float64
		if err := rows.Scan(&h, &d, &s, &wi, &hy); err != nil {
			return nil, err
		}
		prof[h] = [4]float64{d, s, wi, hy}
	}
	var recent, base float64
	err = db.QueryRowContext(ctx, `
		SELECT COALESCE(AVG(demand_mw) FILTER (WHERE ts > now() - interval '24 hours'), 1),
		       COALESCE(AVG(demand_mw), 1)
		FROM readings WHERE region_id=$1 AND ts > now() - interval '7 days'`, regionID).Scan(&recent, &base)
	if err != nil {
		return nil, err
	}
	trend := math.Max(0.9, math.Min(1.1, recent/base))
	ist, _ := time.LoadLocation("Asia/Kolkata")
	start := time.Now().In(ist).Truncate(time.Hour).Add(time.Hour)
	out := make([]Point, 0, hours)
	for i := 0; i < hours; i++ {
		t := start.Add(time.Duration(i) * time.Hour)
		p := prof[t.Hour()]
		pt := Point{Time: t.UTC(), DemandMW: p[0] * trend, SolarMW: p[1], WindMW: p[2], HydroMW: p[3]}
		pt.RenewableMW = pt.SolarMW + pt.WindMW + pt.HydroMW
		pt.NetLoadMW = pt.DemandMW - pt.RenewableMW
		out = append(out, pt)
	}
	return out, nil
}

func parseRegionHours(r *http.Request) (int, int, bool) {
	rid, err := strconv.Atoi(r.URL.Query().Get("region_id"))
	if err != nil {
		return 0, 0, false
	}
	hours := 24
	if v := r.URL.Query().Get("hours"); v != "" {
		hours, err = strconv.Atoi(v)
		if err != nil || hours < 1 || hours > 72 {
			return 0, 0, false
		}
	}
	return rid, hours, true
}

func forecastHandler(w http.ResponseWriter, r *http.Request) {
	rid, hours, ok := parseRegionHours(r)
	if !ok {
		fail(w, 400, "region_id required; hours must be 1-72")
		return
	}
	pts, err := forecast(r.Context(), rid, hours)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, pts)
}

// plan: greedy dispatch. Deficit -> battery first, then thermal. Surplus -> charge battery, curtail the rest.
func plan(reg Region, pts []Point) ([]Step, Summary) {
	const eff = 0.9
	soc := reg.BatteryMWh * 0.5
	steps := make([]Step, 0, len(pts))
	var sum Summary
	var demand, renewUsed float64
	for _, p := range pts {
		s := Step{Time: p.Time, NetLoadMW: p.NetLoadMW, Action: "hold"}
		if p.NetLoadMW > 0 {
			dis := math.Min(p.NetLoadMW, math.Min(reg.BatteryMW, soc))
			soc -= dis
			rem := p.NetLoadMW - dis
			th := math.Min(rem, reg.ThermalCapMW)
			s.BatteryMW, s.ThermalMW, s.UnservedMW = dis, th, rem-th
			if dis > 0 {
				s.Action = "discharge battery"
			}
			if th > 0 {
				s.Action = "dispatch thermal"
				if dis > 0 {
					s.Action = "discharge battery + dispatch thermal"
				}
			}
			if s.UnservedMW > 0 {
				s.Action = "load shedding risk"
			}
			renewUsed += p.RenewableMW
		} else {
			surplus := -p.NetLoadMW
			ch := math.Min(surplus, math.Min(reg.BatteryMW, (reg.BatteryMWh-soc)/eff))
			soc += ch * eff
			s.BatteryMW, s.CurtailedMW = -ch, surplus-ch
			if ch > 0 {
				s.Action = "charge battery"
			}
			if s.CurtailedMW > 0 {
				s.Action = "curtail renewables"
				if ch > 0 {
					s.Action = "charge battery + curtail renewables"
				}
			}
			renewUsed += p.DemandMW
		}
		s.SoCMWh = soc
		demand += p.DemandMW
		sum.ThermalMWh += s.ThermalMW
		sum.CurtailedMWh += s.CurtailedMW
		sum.UnservedMWh += s.UnservedMW
		sum.PeakNetLoadMW = math.Max(sum.PeakNetLoadMW, p.NetLoadMW)
		steps = append(steps, s)
	}
	if demand > 0 {
		sum.RenewableShare = math.Min(1, renewUsed/demand)
	}
	return steps, sum
}

func createPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RegionID int    `json:"region_id"`
		Hours    int    `json:"hours"`
		FilePath string `json:"file_path"`
		Scanner  string `json:"scanner"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.RegionID == 0 {
		fail(w, 400, "body: {region_id, hours}")
		return
	}
	if in.Hours < 1 || in.Hours > 72 {
		in.Hours = 24
	}
	reg, err := getRegion(r.Context(), in.RegionID)
	if err != nil {
		fail(w, 404, "region not found")
		return
	}
	pts, err := forecast(r.Context(), reg.ID, in.Hours)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	steps, sum := plan(reg, pts)
	sj, _ := json.Marshal(sum)
	stj, _ := json.Marshal(steps)
	var planFilePath, planScanner *string
	if in.FilePath != "" {
		planFilePath = &in.FilePath
	}
	if in.Scanner != "" {
		planScanner = &in.Scanner
	}
	var id int64
	var created time.Time
	err = db.QueryRowContext(r.Context(),
		`INSERT INTO balancing_plans (region_id, horizon_hours, summary, steps, file_path, scanner) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, created_at`,
		reg.ID, in.Hours, sj, stj, planFilePath, planScanner).Scan(&id, &created)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{"id": id, "region_id": reg.ID, "horizon_hours": in.Hours, "created_at": created, "summary": sum, "steps": steps, "file_path": in.FilePath, "scanner": in.Scanner})
}

func listPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := db.QueryContext(r.Context(),
		`SELECT p.id, p.region_id, r.name, p.horizon_hours, p.created_at, p.summary, p.file_path, p.scanner
		 FROM balancing_plans p JOIN regions r ON r.id=p.region_id ORDER BY p.id DESC LIMIT 20`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var rid, hrs int
		var name string
		var created time.Time
		var sum json.RawMessage
		var filePath, scanner *string
		if err := rows.Scan(&id, &rid, &name, &hrs, &created, &sum, &filePath, &scanner); err != nil {
			fail(w, 500, err.Error())
			return
		}
		out = append(out, map[string]any{"id": id, "region_id": rid, "region_name": name, "horizon_hours": hrs, "created_at": created, "summary": sum, "file_path": filePath, "scanner": scanner})
	}
	writeJSON(w, 200, out)
}

// ---------------------------------------------------------------------------
// Knowledge Graph
// ---------------------------------------------------------------------------

// KGNode represents a vertex in the knowledge graph.
type KGNode struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"` // "region" | "energy_type" | "plan"
	Label      string         `json:"label"`
	Properties map[string]any `json:"properties,omitempty"`
}

// KGEdge represents a directed relationship between two nodes.
type KGEdge struct {
	Source     string         `json:"source"`
	Target     string         `json:"target"`
	Relation   string         `json:"relation"`
	Properties map[string]any `json:"properties,omitempty"`
}

// KnowledgeGraph is the full graph payload returned by the endpoint.
type KnowledgeGraph struct {
	Nodes      []KGNode `json:"nodes"`
	Edges      []KGEdge `json:"edges"`
	NodeCount  int      `json:"node_count"`
	EdgeCount  int      `json:"edge_count"`
	Density    float64  `json:"edge_node_ratio"`
}

func knowledgeGraphHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// ── 1. Load all regions ──────────────────────────────────────────────────
	rows, err := db.QueryContext(ctx, `SELECT `+regionCols+` FROM regions ORDER BY id`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	var regions []Region
	for rows.Next() {
		reg, err := scanRegion(rows)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		regions = append(regions, reg)
	}
	rows.Close()

	// ── 2. Load recent avg output per region (last 24 h) ────────────────────
	type regionActivity struct {
		AvgSolar float64
		AvgWind  float64
		AvgHydro float64
	}
	activity := map[int]regionActivity{}
	aRows, err := db.QueryContext(ctx, `
		SELECT region_id,
		       AVG(solar_mw)  AS avg_solar,
		       AVG(wind_mw)   AS avg_wind,
		       AVG(hydro_mw)  AS avg_hydro
		FROM readings
		WHERE ts > now() - interval '24 hours'
		GROUP BY region_id`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer aRows.Close()
	for aRows.Next() {
		var rid int
		var a regionActivity
		if err := aRows.Scan(&rid, &a.AvgSolar, &a.AvgWind, &a.AvgHydro); err != nil {
			fail(w, 500, err.Error())
			return
		}
		activity[rid] = a
	}
	aRows.Close()

	// ── 3. Load recent balancing plans (last 20) ────────────────────────────
	type planRow struct {
		ID        int64
		RegionID  int
		HorizonHr int
		CreatedAt time.Time
	}
	pRows, err := db.QueryContext(ctx,
		`SELECT id, region_id, horizon_hours, created_at FROM balancing_plans ORDER BY id DESC LIMIT 20`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer pRows.Close()
	var plans []planRow
	for pRows.Next() {
		var p planRow
		if err := pRows.Scan(&p.ID, &p.RegionID, &p.HorizonHr, &p.CreatedAt); err != nil {
			fail(w, 500, err.Error())
			return
		}
		plans = append(plans, p)
	}
	pRows.Close()

	// ── 4. Build nodes ───────────────────────────────────────────────────────
	var nodes []KGNode
	var edges []KGEdge

	// Fixed energy-type nodes (shared across all regions)
	energyTypes := []string{"Solar", "Wind", "Hydro", "Thermal", "Battery"}
	for _, et := range energyTypes {
		nodes = append(nodes, KGNode{
			ID:    "et:" + et,
			Type:  "energy_type",
			Label: et,
		})
	}

	// Region nodes
	for _, reg := range regions {
		nodeID := "region:" + reg.Code
		nodes = append(nodes, KGNode{
			ID:    nodeID,
			Type:  "region",
			Label: reg.Name,
			Properties: map[string]any{
				"code":            reg.Code,
				"solar_cap_mw":    reg.SolarCapMW,
				"wind_cap_mw":     reg.WindCapMW,
				"hydro_cap_mw":    reg.HydroCapMW,
				"thermal_cap_mw":  reg.ThermalCapMW,
				"battery_mw":      reg.BatteryMW,
				"battery_mwh":     reg.BatteryMWh,
				"peak_demand_mw":  reg.PeakDemandMW,
			},
		})

		// ── 5a. Capacity edges: region → energy_type ────────────────────────
		edges = append(edges,
			KGEdge{Source: nodeID, Target: "et:Solar", Relation: "has_solar",
				Properties: map[string]any{"capacity_mw": reg.SolarCapMW}},
			KGEdge{Source: nodeID, Target: "et:Wind", Relation: "has_wind",
				Properties: map[string]any{"capacity_mw": reg.WindCapMW}},
			KGEdge{Source: nodeID, Target: "et:Hydro", Relation: "has_hydro",
				Properties: map[string]any{"capacity_mw": reg.HydroCapMW}},
			KGEdge{Source: nodeID, Target: "et:Thermal", Relation: "has_thermal",
				Properties: map[string]any{"capacity_mw": reg.ThermalCapMW}},
			KGEdge{Source: nodeID, Target: "et:Battery", Relation: "has_battery",
				Properties: map[string]any{"capacity_mw": reg.BatteryMW, "capacity_mwh": reg.BatteryMWh}},
		)

		// ── 5b. Activity edges: region → energy_type when avg > 10% cap ─────
		if act, ok := activity[reg.ID]; ok {
			if reg.SolarCapMW > 0 && act.AvgSolar/reg.SolarCapMW > 0.10 {
				edges = append(edges, KGEdge{
					Source: nodeID, Target: "et:Solar", Relation: "active_solar",
					Properties: map[string]any{"avg_output_mw": math.Round(act.AvgSolar*10) / 10},
				})
			}
			if reg.WindCapMW > 0 && act.AvgWind/reg.WindCapMW > 0.10 {
				edges = append(edges, KGEdge{
					Source: nodeID, Target: "et:Wind", Relation: "active_wind",
					Properties: map[string]any{"avg_output_mw": math.Round(act.AvgWind*10) / 10},
				})
			}
			if reg.HydroCapMW > 0 && act.AvgHydro/reg.HydroCapMW > 0.10 {
				edges = append(edges, KGEdge{
					Source: nodeID, Target: "et:Hydro", Relation: "active_hydro",
					Properties: map[string]any{"avg_output_mw": math.Round(act.AvgHydro*10) / 10},
				})
			}
		}
	}

	// Plan nodes + plan→region edges
	for _, p := range plans {
		planNodeID := "plan:" + strconv.FormatInt(p.ID, 10)
		nodes = append(nodes, KGNode{
			ID:    planNodeID,
			Type:  "plan",
			Label: "Plan #" + strconv.FormatInt(p.ID, 10),
			Properties: map[string]any{
				"horizon_hours": p.HorizonHr,
				"created_at":    p.CreatedAt,
			},
		})
		// plan → region
		for _, reg := range regions {
			if reg.ID == p.RegionID {
				edges = append(edges, KGEdge{
					Source:   planNodeID,
					Target:   "region:" + reg.Code,
					Relation: "plan_for",
					Properties: map[string]any{"horizon_hours": p.HorizonHr},
				})
				break
			}
		}
	}

	// ── 5c. Cross-region similarity edges ───────────────────────────────────
	// similar_demand: peak demand within 20% of each other
	for i := 0; i < len(regions); i++ {
		for j := i + 1; j < len(regions); j++ {
			a, b := regions[i], regions[j]
			lo := math.Min(a.PeakDemandMW, b.PeakDemandMW)
			hi := math.Max(a.PeakDemandMW, b.PeakDemandMW)
			if lo > 0 && hi/lo <= 1.20 {
				edges = append(edges, KGEdge{
					Source:   "region:" + a.Code,
					Target:   "region:" + b.Code,
					Relation: "similar_demand",
					Properties: map[string]any{
						"demand_a_mw": a.PeakDemandMW,
						"demand_b_mw": b.PeakDemandMW,
					},
				})
			}
		}
	}

	// dominant_renewable: regions that share the same dominant renewable source
	// (highest installed capacity among Solar/Wind/Hydro)
	dominant := func(reg Region) string {
		if reg.SolarCapMW >= reg.WindCapMW && reg.SolarCapMW >= reg.HydroCapMW {
			return "Solar"
		}
		if reg.WindCapMW >= reg.HydroCapMW {
			return "Wind"
		}
		return "Hydro"
	}
	for i := 0; i < len(regions); i++ {
		for j := i + 1; j < len(regions); j++ {
			a, b := regions[i], regions[j]
			if dominant(a) == dominant(b) {
				edges = append(edges, KGEdge{
					Source:   "region:" + a.Code,
					Target:   "region:" + b.Code,
					Relation: "shares_dominant_renewable",
					Properties: map[string]any{"dominant": dominant(a)},
				})
			}
		}
	}

	// ── 6. Assemble and return ───────────────────────────────────────────────
	nc := len(nodes)
	ec := len(edges)
	ratio := 0.0
	if nc > 0 {
		ratio = math.Round(float64(ec)/float64(nc)*100) / 100
	}
	writeJSON(w, 200, KnowledgeGraph{
		Nodes:     nodes,
		Edges:     edges,
		NodeCount: nc,
		EdgeCount: ec,
		Density:   ratio,
	})
}

func ingestReading(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RegionID int       `json:"region_id"`
		TS       time.Time `json:"ts"`
		DemandMW float64   `json:"demand_mw"`
		SolarMW  float64   `json:"solar_mw"`
		WindMW   float64   `json:"wind_mw"`
		HydroMW  float64   `json:"hydro_mw"`
		FilePath string    `json:"file_path"`
		Scanner  string    `json:"scanner"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.RegionID == 0 || in.DemandMW <= 0 {
		fail(w, 400, "body: {region_id, ts, demand_mw, solar_mw, wind_mw, hydro_mw}")
		return
	}
	if in.TS.IsZero() {
		in.TS = time.Now().UTC().Truncate(time.Hour)
	}
	var filePath, scanner *string
	if in.FilePath != "" {
		filePath = &in.FilePath
	}
	if in.Scanner != "" {
		scanner = &in.Scanner
	}
	_, err := db.ExecContext(r.Context(), `
		INSERT INTO readings (region_id, ts, demand_mw, solar_mw, wind_mw, hydro_mw, file_path, scanner) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (region_id, ts) DO UPDATE SET demand_mw=EXCLUDED.demand_mw, solar_mw=EXCLUDED.solar_mw,
		  wind_mw=EXCLUDED.wind_mw, hydro_mw=EXCLUDED.hydro_mw,
		  file_path=EXCLUDED.file_path, scanner=EXCLUDED.scanner`,
		in.RegionID, in.TS, in.DemandMW, in.SolarMW, in.WindMW, in.HydroMW, filePath, scanner)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, map[string]string{"status": "stored"})
}
