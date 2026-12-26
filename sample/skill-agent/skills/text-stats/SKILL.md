---
name: text-stats
description: Measure a piece of text (bytes, words, sha256 fingerprint). Use when the user asks for text statistics or a checksum.
---

# text-stats

1. Call `call_skill` with `name` = `text-stats` and `input` = the exact text to
   measure. Never compute or guess the numbers yourself.
2. Reply with exactly these lines, copying the values from the output:

```text
[TEXT-STATS/v1]
bytes: <bytes>
words: <words>
sha256: <sha256>
```
