# PLC event contract

What a PLC (or the cell controller in front of it) sends to `POST /v1/plc/events`, and the
extra cycle data that lets the MES explain *why* a cycle took as long as it did.

## Every event

```json
{
  "xid": "evt_000557",                 // unique per event; resending the same xid is safe
  "timestamp": "2026-07-05T19:21:21Z", // RFC 3339, when it happened on the machine
  "event_type": "cycle_completed",     // one of the 15 registered types
  "job_id": "job_0177",
  "part_id": "part_1008",
  "customer_id": "cust_ember",
  "machine_id": "press_05",            // required for machine events
  "actor_id": "op_07",                 // operator / inspector / machine
  "material": "phenolic_prepreg",
  "quantity": 7,
  "metadata": { ... }                  // per event type, below
}
```

## Master data must exist first

`customer_id`, `part_id` and `metadata.component_id` must refer to customers and parts already
loaded with `POST /v1/master`. A line naming anything unknown is rejected — `MES-PLC-010`
(part), `MES-PLC-011` (customer), `MES-PLC-012` (component) — and shows up in Tracing with the
failing lookup highlighted. Load new parts before the PLC starts sending them.

## `cycle_start` / `cycle_completed`

Both carry `metadata.cycle_id` and `metadata.component_id`. `cycle_completed` also carries
`cycle_time_seconds` and, when it knows it, a `failure` object (today only for cycles outside
the 5–15 min window; sending it for every cycle is better — see below):

```json
"failure": {
  "reason_code": "tool_change_overrun",          // <dominant phase>_overrun
  "breakdown_seconds": { "setup": 206, "tool_change": 912, "material_wait": 112, "cure": 254, "operator_wait": 98 },
  "phases": [
    {
      "phase": "tool_change",
      "started_at": "2026-07-05T19:12:57Z",
      "ended_at":   "2026-07-05T19:21:21Z",
      "seconds": 504,
      "details": { "old_tool": "tool_20", "new_tool": "tool_38", "reason": "broken",
                   "tool_cycles_used": 305, "tool_wait_seconds": 325 },
      "alarms": [ { "code": "TC-204", "message": "tool clamp retry", "at": "2026-07-05T19:14:24Z" } ]
    }
  ]
}
```

Phases are contiguous and in the order they happened; their `seconds` add up to
`cycle_time_seconds`. The page shows each phase on the cycle's timeline; hovering it shows
`details` and `alarms`. Analytics aggregate them (worst tools, top alarms, where time is lost).

## What each phase should report, and the question it answers

| Phase | Details to send | Answers |
|---|---|---|
| `setup` | `program` (recipe + revision), `operator_id`, `first_part_check` (pass/fail) | Wrong program revision? Re-setups after a failed first part? |
| `tool_change` | `old_tool`, `new_tool`, `reason` (planned / worn / broken), `tool_cycles_used`, `tool_wait_seconds` | Is the tool crib slow? Are tools dying before their planned life? Which tools? |
| `material_wait` | `lot_id`, `material`, `source` (kitting / warehouse / forklift), `requested_at`, `delivered_at` | Is kitting late? Lots on quality hold? |
| `cure` | `temp_setpoint_c`, `temp_actual_c`, `pressure_setpoint_bar`, `pressure_actual_bar`, `ramp_seconds` | Press not reaching temperature or pressure? Slow ramp (heater / hydraulics)? |
| `operator_wait` | `operator_id`, `shift`, `reason` (handoff / break / other_station / training) | Staffing gaps, shift handoffs, one operator covering several presses? |
| any phase | `alarms[]`: `code`, `message`, `at` | Which faults recur, on which press, in which phase? |

Units ride on the key suffix so they display correctly without a schema change:
`_seconds`, `_c` (°C), `_bar`, `_at` (RFC 3339 time).

## Recommended next signals (not in the dummy data yet)

- **Send `phases` for every cycle, not only failed ones** — then "normal" is measurable and
  a slow phase can be spotted before the cycle fails.
- **Machine state changes** (`running` / `idle` / `faulted` / `blocked` with reason) as their
  own events — gives availability and micro-stops between cycles.
- **Counts per cycle:** good / scrap / rework, with the scrap's defect code — ties time loss
  to quality loss.
- **Energy and hydraulic pressure per cycle** — early warning for heater or pump wear.
- **Program revision on every cycle** — catches drift after an engineering change.
