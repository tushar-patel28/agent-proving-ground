Written by Tushar, Dec 9, 2026, before TestControlledFailureP2 was ever run. Committed at da7b94f.

My prediction is informed by the November 11 incident, the 117 of 128 saved traces that showed at least one open probe while Start was still waiting, and the recent [open, open, blocked] sequence. With the wait disabled, I expect the first trigger pod’s first probe after Start returns to show open. My estimate is one or two open probes before the first blocked probe, with egress closing within roughly one second. With the wait enabled, I expect every probe after Start returns to show blocked.
