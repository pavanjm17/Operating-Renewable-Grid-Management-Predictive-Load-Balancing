import { useEffect, useState } from "react";
import { Area, CartesianGrid, ComposedChart, Legend, Line, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { api, KnowledgeGraph, OverviewRow, Plan, Point, Region } from "./api";

const mw = (v: number) => Math.round(v).toLocaleString("en-IN");
const hhmm = (iso: string) =>
  new Date(iso).toLocaleTimeString("en-IN", { hour: "2-digit", minute: "2-digit", hour12: false, timeZone: "Asia/Kolkata" });

export default function App() {
  const [regions, setRegions] = useState<Region[]>([]);
  const [overview, setOverview] = useState<OverviewRow[]>([]);
  const [regionId, setRegionId] = useState<number | null>(null);
  const [hours, setHours] = useState(24);
  const [points, setPoints] = useState<Point[]>([]);
  const [plan, setPlan] = useState<Plan | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [kg, setKg] = useState<KnowledgeGraph | null>(null);
  const [kgBusy, setKgBusy] = useState(false);
  const [dark, setDark] = useState(() => window.matchMedia("(prefers-color-scheme: dark)").matches);

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", dark ? "dark" : "light");
  }, [dark]);

  useEffect(() => {
    Promise.all([api.regions(), api.overview()])
      .then(([r, o]) => { setRegions(r); setOverview(o); setRegionId(r[0]?.id ?? null); })
      .catch((e) => setError(e.message));
  }, []);

  useEffect(() => {
    if (regionId == null) return;
    setPlan(null);
    api.forecast(regionId, hours).then(setPoints).catch((e) => setError(e.message));
  }, [regionId, hours]);

  const generate = async () => {
    if (regionId == null) return;
    setBusy(true);
    try { setPlan(await api.createPlan(regionId, hours)); setError(""); }
    catch (e) { setError((e as Error).message); }
    finally { setBusy(false); }
  };

  const loadKg = async () => {
    setKgBusy(true);
    try { setKg(await api.knowledgeGraph()); setError(""); }
    catch (e) { setError((e as Error).message); }
    finally { setKgBusy(false); }
  };

  const chart = points.map((p) => ({ t: hhmm(p.time), Demand: Math.round(p.demand_mw), Solar: Math.round(p.solar_mw), Wind: Math.round(p.wind_mw), Hydro: Math.round(p.hydro_mw) }));

  const downloadPlanCsv = () => {
    if (!plan) return;
    const header = ["Hour", "Net load MW", "Battery MW", "Thermal MW", "Curtailed MW", "Battery charge MWh", "Action"];
    const rows = plan.steps.map((s) => [
      hhmm(s.time),
      Math.round(s.net_load_mw),
      Math.round(s.battery_mw),
      Math.round(s.thermal_mw),
      Math.round(s.curtailed_mw),
      Math.round(s.soc_mwh),
      s.action,
    ]);
    const csv = [header, ...rows].map((r) => r.join(",")).join("\n");
    const blob = new Blob([csv], { type: "text/csv" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `balancing-plan-${plan.id}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <main>
      <header>
        <div className="header-text">
          <h1>Grid balancer</h1>
          <p>Renewable output against forecast demand, state by state. Times in IST.</p>
        </div>
        <button
          className="theme-toggle"
          onClick={() => setDark((d) => !d)}
          aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
        >
          {dark ? "☀ Light" : "☾ Dark"}
        </button>
      </header>

      {error && <div className="error" role="alert">{error}</div>}

      <section aria-label="Current grid state">
        <h2>Right now</h2>
        <div className="table-wrap">
          <table>
            <thead><tr><th>State</th><th>Demand MW</th><th>Solar</th><th>Wind</th><th>Hydro</th><th>Renewable share</th><th>Status</th></tr></thead>
            <tbody>
              {overview.map((o) => (
                <tr key={o.region_id} className={o.region_id === regionId ? "active" : ""} onClick={() => setRegionId(o.region_id)}>
                  <td>{o.name}</td><td>{mw(o.demand_mw)}</td><td>{mw(o.solar_mw)}</td><td>{mw(o.wind_mw)}</td><td>{mw(o.hydro_mw)}</td>
                  <td><span className="bar"><i style={{ width: `${o.renewable_share * 100}%` }} /></span>{Math.round(o.renewable_share * 100)}%</td>
                  <td><span className={`pill ${o.status}`}>{o.status}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section aria-label="Forecast">
        <div className="toolbar">
          <h2>Forecast</h2>
          <select value={regionId ?? ""} onChange={(e) => setRegionId(Number(e.target.value))} aria-label="State">
            {regions.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
          </select>
          <select value={hours} onChange={(e) => setHours(Number(e.target.value))} aria-label="Horizon">
            {[12, 24, 48].map((h) => <option key={h} value={h}>Next {h} hours</option>)}
          </select>
          <button onClick={generate} disabled={busy}>{busy ? "Planning…" : "Generate balancing plan"}</button>
        </div>
        <div className="chart">
          <ResponsiveContainer width="100%" height={320}>
            <ComposedChart data={chart}>
              <CartesianGrid stroke="#d9dce3" strokeDasharray="3 3" />
              <XAxis dataKey="t" interval={Math.ceil(chart.length / 12)} />
              <YAxis tickFormatter={(v) => `${v / 1000}k`} />
              <Tooltip />
              <Legend />
              <Area type="monotone" dataKey="Solar" stackId="r" stroke="#e8a317" fill="#f6d77a" />
              <Area type="monotone" dataKey="Wind" stackId="r" stroke="#2a8c82" fill="#8fd0c8" />
              <Area type="monotone" dataKey="Hydro" stackId="r" stroke="#2f5d9e" fill="#9bb8e3" />
              <Line type="monotone" dataKey="Demand" stroke="#1b1f3b" strokeWidth={2.5} dot={false} />
            </ComposedChart>
          </ResponsiveContainer>
        </div>
      </section>

      {plan && (
        <section aria-label="Balancing plan">
          <div className="toolbar">
            <h2>Balancing plan</h2>
            <button onClick={downloadPlanCsv}>Download CSV</button>
          </div>
          <dl className="summary">
            <div><dt>Renewable share</dt><dd>{Math.round(plan.summary.renewable_share * 100)}%</dd></div>
            <div><dt>Thermal needed</dt><dd>{mw(plan.summary.thermal_mwh)} MWh</dd></div>
            <div><dt>Renewables curtailed</dt><dd>{mw(plan.summary.curtailed_mwh)} MWh</dd></div>
            <div><dt>Unserved load</dt><dd>{mw(plan.summary.unserved_mwh)} MWh</dd></div>
          </dl>
          <div className="table-wrap">
            <table>
              <thead><tr><th>Hour</th><th>Net load MW</th><th>Battery MW</th><th>Thermal MW</th><th>Curtailed MW</th><th>Battery charge MWh</th><th>Action</th></tr></thead>
              <tbody>
                {plan.steps.map((s) => (
                  <tr key={s.time}>
                    <td>{hhmm(s.time)}</td><td>{mw(s.net_load_mw)}</td><td>{mw(s.battery_mw)}</td><td>{mw(s.thermal_mw)}</td><td>{mw(s.curtailed_mw)}</td><td>{mw(s.soc_mwh)}</td><td>{s.action}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}
      <section aria-label="Knowledge graph">
        <div className="toolbar">
          <h2>Knowledge Graph</h2>
          <button onClick={loadKg} disabled={kgBusy}>{kgBusy ? "Loading…" : "Build knowledge graph"}</button>
        </div>
        {kg && (
          <>
            <dl className="summary">
              <div><dt>Nodes</dt><dd>{kg.node_count}</dd></div>
              <div><dt>Edges</dt><dd>{kg.edge_count}</dd></div>
              <div><dt>Edge / node ratio</dt><dd>{kg.edge_node_ratio.toFixed(2)}</dd></div>
            </dl>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr><th>Source</th><th>Relation</th><th>Target</th></tr>
                </thead>
                <tbody>
                  {kg.edges.map((e, i) => (
                    <tr key={i}>
                      <td>{kg.nodes.find((n) => n.id === e.source)?.label ?? e.source}</td>
                      <td><span className="pill balanced">{e.relation}</span></td>
                      <td>{kg.nodes.find((n) => n.id === e.target)?.label ?? e.target}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        )}
      </section>
    </main>
  );
}
