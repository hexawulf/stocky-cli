# Stocky Discovery Test Fixtures

These 12 synthetic JSON fixtures are copied verbatim from the parent project
[hexawulf/stocky](https://github.com/hexawulf/stocky), path `tools/fixtures/*.json`,
at commit `529ac13` (`Merge pull request #16 from hexawulf/integration/s-plus-1.4.0`).

- **Licence:** MIT (Copyright (c) 2026 Erling Wulf Weinreich (0xWulf))
- **Purpose:** Verify `stocky-cli --from-json` compatibility with `stocky.discovery/1`
  (`vm-refused.json`) and `stocky.discovery/2` (the remaining 10 valid snapshots),
  verify hostile input sanitization (`hostile-strings.json`), and verify exit code 5
  on malformed JSON (`invalid-json.json`).
- **Privacy test note:** These input fixtures intentionally include synthetic
  `hostname`, `machineIdHash`, `serial`, and MAC address values to prove that
  `stocky-cli` strips every one of them before producing a `stocky.card/1` snapshot
  or rendering a PNG card.
