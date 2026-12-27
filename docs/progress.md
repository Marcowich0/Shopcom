# Progress

Work on version 1, on branch `v1`. Updated by the orchestrating agent.

| # | Part | Built | Reviewed |
| --- | --- | --- | --- |
| 0 | Shared types and architecture | yes | yes |
| 1 | Safe fetching, page parsing, matching, exchange rates | yes | yes, findings fixed |
| 2 | Connectors: Proshop, Power, Computersalg, AV-Cables | yes | yes, findings fixed |
| 3 | Connectors: Bambu Lab, AliExpress, other shops, Farnell | yes | yes, findings fixed |
| 4 | Buying plan, tested against brute force | yes | yes, findings fixed |
| 5 | Database, login, use cases, API | yes | yes, findings fixed |
| 6 | Web app: List, Buying plan, Item, History, Settings, phone | yes | yes, findings fixed |
| 7 | Docker image, CI, end-to-end tests | yes | checked by running it |
| 8 | Deployment stack (pull request in a private repository) | yes | yes, findings fixed |
| 9 | Published image tested with the four links | yes | all four as expected |
| 10 | Projects, and separate orders for Personal and Company | yes | checked with tests |
| 11 | Sharing an order through a link, and running without Cloudflare Access | yes | checked with tests |
| 12 | Following parcels from forwarded mails, and an MCP server for agents | yes | checked with tests |

## Decisions and findings

See [architecture.md](architecture.md) for design decisions.

The fixes after review were checked with tests and by the orchestrating agent, not by a
second fresh reviewer.

Not proven yet:

- AV-Cables with an agent profile of our own. It worked with the example profile that the
  platform publishes for trying things out.
- Farnell with a real API key.
- Reading real mails with a real Claude API key, and what it costs. Tests use made-up mails and
  a stand-in for Claude.
- Mails that come through Cloudflare Email Routing.
- Cloudflare Access, installing on a phone, the share menu and the Apple Shortcut, which
  need the deployed app.
- What Bambu Lab charges at a Danish checkout.
