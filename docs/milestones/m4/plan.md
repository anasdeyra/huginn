# M4 Text normalisation: plan

Status: draft, recorded on 2026-12-09 from research. Not scoped yet. M4 starts after M3, once several channels are live, so the rules and the model are built and measured on text from more than one supplier. The public v0.1 release moved to M5.

## Goal

Turn the supplier's free text and its metadata into the canonical `air` fields, accurately and fast, on a CPU or a small GPU:

- **Services and inclusions.** Bag, seat, meal and bundle descriptions become a `ServiceKind` and an `Allowance` (pieces, kilograms). Today a service with no known code is `ServiceOther` and keeps only its name.
- **Fare rules.** `RuleText` becomes `Change`, `Cancel` and `NoShow` penalties in `Conditions`. This reverses the rule that Huginn never parses rule text (D75).

```mermaid
flowchart LR
  IN["Supplier text<br/>plus metadata"] --> R{"Rules<br/>match?"}
  R -- yes --> OUT["Canonical fields"]
  R -- no --> C{"Cache<br/>hit?"}
  C -- yes --> OUT
  C -- no --> U["Unknown now:<br/>ServiceOther, nil penalty"]
  C -- no --> Q["Background queue"] --> M["Small model,<br/>constrained JSON"] --> V{"Valid?"}
  V -- yes --> CS["Cache"]
  V -- no --> L["Log, stay unknown"]
```

## Recommended setup

1. **Rules first, no model.** Map structured metadata before reading text: RFIC and RFISC codes, NDC `BaggageAllowance` pieces and weights, penalty amounts the supplier states. Then regex for common wording such as `23KG`, `2PC` or `NON REFUNDABLE`. Expected to cover most input in microseconds, with the same answer every time.
2. **Cache by a hash of carrier, code and normalised text.** Each airline has a small, fixed set of service and rule wordings, so the hit rate should approach 100% after warm-up.
3. **Model only on a cache miss, never on the search path.** The miss returns unknown at once: `ServiceOther` with its name, or a nil penalty. A background job runs the model and fills the cache, so search latency never depends on the model.
4. **Validate every model output.** Check the kind against the closed vocabulary, pieces and kilograms against sane ranges, and the currency. A failed check leaves the field unknown. Small models more often return valid JSON with wrong values than broken JSON ("The Constraint Tax", 2026), so constrained decoding alone is not enough.

### Models

| Task | Candidate | Why |
|---|---|---|
| Service kind and allowance | GLiNER2 (`fastino/gliner2-base-v1`, 205M, or the 74M `gliner2.5-small`) | Encoder built for CPU. One pass classifies and extracts against a schema, in tens of milliseconds. It extracts spans of the input, so it cannot invent values |
| Fare rules into penalties | NuExtract-2.0-2B GGUF (Q4) on llama.cpp, or a 1.5B to 3B Qwen-class model with JSON schema or GBNF constrained decoding | Nested, conditional output needs a small generative model. Estimated 1 to 3 s per text on CPU and under 300 ms on a small GPU, acceptable only behind the cache and the queue |
| Later, if accuracy is short | LoRA fine-tune of a 1B to 2B model on a few hundred labelled pairs collected from cache misses | On one narrow domain this usually beats larger general models |

The model runs as a separate process, a llama.cpp server or a small Python service for GLiNER2. Huginn stays pure Go and calls it over HTTP. None of the latency figures above are measured yet. M4 measures them on recorded text from each channel.

## Safety rules

- The verbatim `RuleText` and the supplier's service name stay beside the parsed fields, always.
- A value the rules or the model cannot state with confidence stays unknown, as D53 and D34 already require. A wrong refund or change penalty misstates money to the traveller, so unknown beats a guess.
- Each parsed field records where it came from (supplier field, rule, or model and its version), so a wrong value can be traced and the cache entry dropped.

## Open before scoping

| Question | Notes |
|---|---|
| Cache scope (D23) | D23 says only search results are cached. Decide whether normalisation results use the `Cache` hook, `Storage`, or a table of their own. They should outlive search TTLs |
| Hook shape | Probably a new hook, such as a `Normalizer`, so Odin can swap the model service or turn it off. Decide its name and where in the engine it runs (adapter, or an offer processor) |
| `air` fields for provenance | Decide how a parsed field records its source and confidence without growing every struct |
| Rule text language | Supplier rule text is mostly English ATPCO categories, but not always. Check each M3 channel |
| Labelled data | Collect and label a test set from recorded payloads of every channel before choosing a model |
| `air/offer.go` comment | `RuleText` says "Huginn never parses it into the structured fields". Change it when the parser lands |

## Sources

- [GLiNER2 paper](https://arxiv.org/html/2507.18546v1) and [model card](https://huggingface.co/fastino/gliner2-large-v1)
- [NuExtract-2.0-2B](https://huggingface.co/numind/NuExtract-2.0-2B), [GGUF build](https://huggingface.co/numind/NuExtract-2.0-2B-GGUF), [NuExtract3](https://huggingface.co/numind/NuExtract3)
- [The Constraint Tax](https://arxiv.org/pdf/2605.26128): validity against correctness for sub-3B models
- [StructureBench, IJCAI 2026](https://www.ijcai.org/proceedings/2026/0267.pdf): constrained decoding on 0.5B to 8B models
- [JSONSchemaBench](https://arxiv.org/pdf/2501.10868): constrained decoding engines compared
