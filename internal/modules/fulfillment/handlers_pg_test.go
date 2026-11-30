package fulfillment

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestPG_FulfillmentHandlers walks the fulfillment lifecycle through the HTTP handlers, not the
// service. Eight handlers on this path had no test at all, and the transitions are the part an
// operator actually drives from the panel.
func TestPG_FulfillmentHandlers(t *testing.T) {
	pool, svc, _ := setupFulfillment(t)
	ctx := context.Background()

	orderA, _ := seedOrderItemGraph(t, ctx, pool, "KHA-ORD-2026-000401", "SKU-FH-1")
	orderB, _ := seedOrderItemGraph(t, ctx, pool, "KHA-ORD-2026-000402", "SKU-FH-2")
	orderC, _ := seedOrderItemGraph(t, ctx, pool, "KHA-ORD-2026-000403", "SKU-FH-3")
	whID := seedWarehouse(t, ctx, pool, "WH-FH")

	newFO := func(orderID string) string {
		t.Helper()
		id, err := svc.CreateFulfillmentOrder(ctx, FulfillmentOrder{
			OrderID: orderID, SourceType: SourceOwnedInventory, WarehouseID: whID,
		})
		if err != nil {
			t.Fatalf("CreateFulfillmentOrder: %v", err)
		}
		return id
	}
	foA := newFO(orderA)

	call := func(h http.HandlerFunc, method string, pv map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/x", nil)
		for k, v := range pv {
			r.SetPathValue(k, v)
		}
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec
	}
	decode := func(rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("body is not JSON: %v (%s)", err, rec.Body.String())
		}
		return body
	}

	// ── detail and the two indexes ──────────────────────────────────────────────
	rec := call(GetFulfillmentOrderHandler(svc), http.MethodGet, map[string]string{"id": foA})
	if rec.Code != http.StatusOK {
		t.Fatalf("detail = %d: %s", rec.Code, rec.Body.String())
	}
	body := decode(rec)
	if body["data"] == nil {
		t.Fatalf("detail has no data: %s", rec.Body.String())
	}
	// The panel renders items and shipments from the same response; a missing key reads as
	// "not loaded" rather than "none".
	if _, ok := body["items"]; !ok {
		t.Fatalf("detail is missing items: %s", rec.Body.String())
	}
	if _, ok := body["shipments"]; !ok {
		t.Fatalf("detail is missing shipments: %s", rec.Body.String())
	}

	rec = call(GetFulfillmentOrderHandler(svc), http.MethodGet,
		map[string]string{"id": "00000000-0000-0000-0000-000000000000"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing detail = %d, want 404", rec.Code)
	}

	rec = call(ListFulfillmentOrdersByOrderHandler(svc), http.MethodGet, map[string]string{"id": orderA})
	if rec.Code != http.StatusOK {
		t.Fatalf("by order = %d: %s", rec.Code, rec.Body.String())
	}
	if data, _ := decode(rec)["data"].([]any); len(data) != 1 {
		t.Fatalf("by order = %v, want one fulfillment order", decode(rec)["data"])
	}

	rec = call(ListShipmentsByFulfillmentHandler(svc), http.MethodGet, map[string]string{"id": foA})
	if rec.Code != http.StatusOK {
		t.Fatalf("shipments = %d: %s", rec.Code, rec.Body.String())
	}
	if data, _ := decode(rec)["data"].([]any); len(data) != 0 {
		t.Fatalf("shipments before one exists = %v", data)
	}

	// ── the lifecycle, one handler per step ─────────────────────────────────────
	steps := []struct {
		name string
		h    http.HandlerFunc
	}{
		{"confirm", ConfirmFulfillmentHandler(svc)},
		{"process", StartProcessingHandler(svc)},
		{"ready", MarkReadyHandler(svc)},
		{"shipped", MarkShippedHandler(svc)},
		{"delivered", MarkDeliveredHandler(svc)},
	}
	advance := func(s struct {
		name string
		h    http.HandlerFunc
	}) {
		t.Helper()
		rec := call(s.h, http.MethodPost, map[string]string{"id": foA})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", s.name, rec.Code, rec.Body.String())
		}
		if ok, _ := decode(rec)["ok"].(bool); !ok {
			t.Fatalf("%s body = %s, want {\"ok\":true}", s.name, rec.Body.String())
		}
	}
	// A shipment is only legal once the order is READY, so the first three steps run before it.
	for _, s := range steps[:3] {
		advance(s)
	}

	// A shipment, so the events route has something real to answer about.
	shID, err := svc.CreateShipment(ctx, Shipment{FulfillmentOrderID: foA, Carrier: "mock"})
	if err != nil {
		t.Fatalf("CreateShipment: %v", err)
	}
	rec = call(ListShipmentsByFulfillmentHandler(svc), http.MethodGet, map[string]string{"id": foA})
	if data, _ := decode(rec)["data"].([]any); len(data) != 1 {
		t.Fatalf("shipments after create = %v, want 1", data)
	}
	rec = call(ListShipmentEventsHandler(svc), http.MethodGet, map[string]string{"id": shID})
	if rec.Code != http.StatusOK {
		t.Fatalf("shipment events = %d: %s", rec.Code, rec.Body.String())
	}
	if _, ok := decode(rec)["data"]; !ok {
		t.Fatalf("events response has no data key: %s", rec.Body.String())
	}

	for _, s := range steps[3:] {
		advance(s)
	}

	// A delivered order cannot be cancelled: the handler must surface the guard as 409, not 500.
	rec = call(CancelFulfillmentHandler(svc), http.MethodPost, map[string]string{"id": foA})
	if rec.Code != http.StatusConflict {
		t.Fatalf("cancel after delivery = %d, want 409: %s", rec.Code, rec.Body.String())
	}

	// ── the two terminal branches from PENDING ──────────────────────────────────
	foB := newFO(orderB)
	if rec := call(RejectFulfillmentHandler(svc), http.MethodPost, map[string]string{"id": foB}); rec.Code != http.StatusOK {
		t.Fatalf("reject = %d: %s", rec.Code, rec.Body.String())
	}
	foC := newFO(orderC)
	if rec := call(CancelFulfillmentHandler(svc), http.MethodPost, map[string]string{"id": foC}); rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d: %s", rec.Code, rec.Body.String())
	}

	// A transition on an id that does not exist is a 404, not a 500.
	rec = call(MarkShippedHandler(svc), http.MethodPost,
		map[string]string{"id": "00000000-0000-0000-0000-000000000000"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing transition = %d, want 404", rec.Code)
	}
}
