const BASE = "/api/v1";

export interface Region { id: number; code: string; name: string; battery_mw: number; battery_mwh: number; thermal_cap_mw: number; }
export interface OverviewRow { region_id: number; code: string; name: string; demand_mw: number; solar_mw: number; wind_mw: number; hydro_mw: number; renewable_share: number; status: "surplus" | "balanced" | "stressed"; }
export interface Point { time: string; demand_mw: number; solar_mw: number; wind_mw: number; hydro_mw: number; renewable_mw: number; net_load_mw: number; }
export interface Step { time: string; net_load_mw: number; battery_mw: number; thermal_mw: number; curtailed_mw: number; unserved_mw: number; soc_mwh: number; action: string; }
export interface Summary { thermal_mwh: number; curtailed_mwh: number; unserved_mwh: number; renewable_share: number; peak_net_load_mw: number; }
export interface Plan { id: number; region_id: number; horizon_hours: number; created_at: string; summary: Summary; steps: Step[]; }

export interface KGNode { id: string; type: "region" | "energy_type" | "plan"; label: string; properties?: Record<string, unknown>; }
export interface KGEdge { source: string; target: string; relation: string; properties?: Record<string, unknown>; }
export interface KnowledgeGraph { nodes: KGNode[]; edges: KGEdge[]; node_count: number; edge_count: number; edge_node_ratio: number; }

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(BASE + path, { headers: { "Content-Type": "application/json" }, ...init });
  if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error ?? res.statusText);
  return res.json();
}

export const api = {
  regions: () => req<Region[]>("/regions"),
  overview: () => req<OverviewRow[]>("/grid/overview"),
  forecast: (regionId: number, hours: number) => req<Point[]>(`/forecast?region_id=${regionId}&hours=${hours}`),
  createPlan: (regionId: number, hours: number) =>
    req<Plan>("/balancing/plans", { method: "POST", body: JSON.stringify({ region_id: regionId, hours }) }),
  knowledgeGraph: () => req<KnowledgeGraph>("/knowledge-graph"),
};
