// admin_lists_pg_test.go covers ListAllFulfillmentOrders and ListAllShipments, the store methods
// behind GET /admin/fulfillment-orders and GET /admin/shipments.
//
// What a mock cannot prove: that the status filter runs in SQL, so the total matches the filter
// rather than the table.
//
// Skipped unless KH_TEST_PG_DSN is set.
package fulfillment

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestPG_ListAllFulfillmentOrders(t *testing.T) {
	pool, svc, _ := setupFulfillment(t)
	ctx := context.Background()

	// Two orders, two different fulfillment orders, one of them moved on.
	orderA, _ := seedOrderItemGraph(t, ctx, pool, "KHA-ORD-2026-000301", "SKU-LIST-1")
	orderB, _ := seedOrderItemGraph(t, ctx, pool, "KHA-ORD-2026-000302", "SKU-LIST-2")
	whID := seedWarehouse(t, ctx, pool, "WH-LIST")

	foA, err := svc.CreateFulfillmentOrder(ctx, FulfillmentOrder{
		OrderID: orderA, SourceType: SourceOwnedInventory, WarehouseID: whID,
	})
	if err != nil {
		t.Fatalf("CreateFulfillmentOrder(A): %v", err)
	}
	if _, err := svc.CreateFulfillmentOrder(ctx, FulfillmentOrder{
		OrderID: orderB, SourceType: SourceOwnedInventory, WarehouseID: whID,
	}); err != nil {
		t.Fatalf("CreateFulfillmentOrder(B): %v", err)
	}
	if err := svc.ConfirmFulfillmentOrder(ctx, foA); err != nil {
		t.Fatalf("ConfirmFulfillmentOrder: %v", err)
	}

	all, total, err := svc.ListAllFulfillmentOrders(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("ListAllFulfillmentOrders(all): %v", err)
	}
	if total != 2 || len(all) != 2 {
		t.Fatalf("empty status must mean all: total=%d len=%d", total, len(all))
	}

	confirmed, n, err := svc.ListAllFulfillmentOrders(ctx, "CONFIRMED", 1, 20)
	if err != nil {
		t.Fatalf("ListAllFulfillmentOrders(CONFIRMED): %v", err)
	}
	if n != 1 || len(confirmed) != 1 || confirmed[0].ID != foA {
		t.Fatalf("the filter must narrow in SQL: total=%d %+v", n, confirmed)
	}
}

func TestPG_ListAllShipments(t *testing.T) {
	pool, svc, _ := setupFulfillment(t)
	ctx := context.Background()

	orderID, _ := seedOrderItemGraph(t, ctx, pool, "KHA-ORD-2026-000303", "SKU-LIST-3")
	whID := seedWarehouse(t, ctx, pool, "WH-LIST2")

	foID, err := svc.CreateFulfillmentOrder(ctx, FulfillmentOrder{
		OrderID: orderID, SourceType: SourceOwnedInventory, WarehouseID: whID,
	})
	if err != nil {
		t.Fatalf("CreateFulfillmentOrder: %v", err)
	}
	if err := svc.ConfirmFulfillmentOrder(ctx, foID); err != nil {
		t.Fatalf("ConfirmFulfillmentOrder: %v", err)
	}
	// §11.3: a shipment is only valid from PROCESSING or READY. CONFIRMED is too early.
	if err := svc.StartProcessing(ctx, foID); err != nil {
		t.Fatalf("StartProcessing: %v", err)
	}
	if _, err := svc.CreateShipment(ctx, Shipment{
		FulfillmentOrderID: foID, Carrier: "TIPAX", ServiceType: "EXPRESS", ShippingCost: 50000,
	}); err != nil {
		t.Fatalf("CreateShipment: %v", err)
	}

	all, total, err := svc.ListAllShipments(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("ListAllShipments(all): %v", err)
	}
	if total != 1 || len(all) != 1 {
		t.Fatalf("want one shipment, got total=%d len=%d", total, len(all))
	}
	if all[0].Carrier != "TIPAX" || all[0].ShippingCost != 50000 {
		t.Fatalf("the row must carry its columns: %+v", all[0])
	}

	none, n, err := svc.ListAllShipments(ctx, "DELIVERED", 1, 20)
	if err != nil {
		t.Fatalf("ListAllShipments(DELIVERED): %v", err)
	}
	if n != 0 || len(none) != 0 {
		t.Fatalf("a status with no rows must report zero: total=%d len=%d", n, len(none))
	}
}

// TestPG_ListHandlersRejectUnknownStatus: the status filter on both indexes is a closed
// set, and the check runs before the query — so it cannot be mistaken for "nothing
// matched", and it costs no rows.
func TestPG_ListHandlersRejectUnknownStatus(t *testing.T) {
	_, svc, _ := setupFulfillment(t)
	cases := []struct {
		name string
		h    http.HandlerFunc
		path string
		bad  string
		good string
	}{
		{"fulfillment orders", ListFulfillmentOrdersHandler(svc), "/api/v1/admin/fulfillment-orders", "PENDNG", FulfillmentPending},
		{"shipments", ListShipmentsHandler(svc), "/api/v1/admin/shipments", "IN_TRANSIT ", ShipmentInTransit},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			get := func(q string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, c.path+"?"+q, nil)
				rec := httptest.NewRecorder()
				c.h(rec, r)
				return rec
			}
			rec := get("status=" + url.QueryEscape(c.bad))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("unknown status %q = %d, want 400: %s", c.bad, rec.Code, rec.Body.String())
			}
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if body["code"] != "unknown_status" {
				t.Fatalf("code = %v, want unknown_status", body["code"])
			}
			if rec := get("status=" + c.good); rec.Code != http.StatusOK {
				t.Fatalf("real status = %d: %s", rec.Code, rec.Body.String())
			}
			var page struct {
				PageSize int `json:"page_size"`
			}
			_ = json.Unmarshal(get("page_size=5000").Body.Bytes(), &page)
			if page.PageSize != 100 {
				t.Fatalf("page_size = %d, want the ceiling 100", page.PageSize)
			}
		})
	}
}
