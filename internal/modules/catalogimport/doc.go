// Module catalogimport — consumer of the Baaravar partner catalog/price snapshot
// (journey A, Keyavar KEY-INT-I1 contract v0.2, KEY-EXEC-001 WA-03).
//
// Files:
//
//	types.go            wire DTOs (PartnerPage/PartnerItem), staged records, commit unit
//	validate.go         page/item validation, canonical integers/timestamps, sentinel errors
//	client.go           PartnerSource seam: HTTPPartner (real) and MockPartner (ADR-ARCH-011)
//	catalogimport_db.go PostgreSQL store (atomic page commit, upsert, quarantine, proposals)
//	service.go          import flow, quarantine-on-invalid, operator mapping and decisions
//	http.go             admin handlers (mounted in cmd/khabavar/routes.go)
//
// Gates enforced by the repository scripts:
//   - ADR-ARCH-011 mock-first seam (PartnerSource + MockPartner + KH_PARTNER_ADAPTER)
//   - ADR-ARCH-013 partner catalog import (docs/adr/ADR-ARCH-013-partner-catalog-import.md)
//   - admin writes audit via Service.audit → auditor.Record (IAM §7)
//   - SQL store methods covered by catalogimport_pg_test.go (audit-pg-coverage.py)
package catalogimport
