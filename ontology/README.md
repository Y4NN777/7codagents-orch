# Ontology

Formal semantic definitions and projections: classes, typed relations, cardinality, identity, time, versions, provenance and access boundaries. See `docs/SYSTEM_DESIGN.md`, Ontology and graph model. Map provenance to PROV-O where useful; evaluate SHACL and RDF export instead of assuming a graph server.

Retain the six views: engineering, code, execution, agent, knowledge and evidence. The v0.6 domain adds provider bindings, external environments and sessions, delegation, invocation and resource leases. Project these into existing views: providers expose capabilities; assignments initiate operations; sessions execute them; leases govern resources; artifacts and evidence retain source, revision and operation identity. A provider claim is not a verified fact. Enforce scope and freshness for projected records.

**Status:** reserved. No ontology, SHACL shape or projection exists. Operational Go types are not a substitute for semantic definitions. Implement the projections when their first query is needed.

Not here: the SQLite schema (ADR-001) or retrieval code.
