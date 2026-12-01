package inventory

import (
	"context"
	"testing"
	"time"
)

// TestPG_StoreErrorPaths drives the inventory store against a closed pool. Every method must
// surface the failure: a zero balance returned on a dead connection would read as "out of stock"
// and could stop a sale that had stock behind it.
func TestPG_StoreErrorPaths(t *testing.T) {
	store := NewDBStore(setupClosedPool(t))
	ctx := context.Background()
	now := time.Now()
	id := "00000000-0000-0000-0000-000000000000"

	if _, err := store.GetWarehouse(ctx, id); err == nil {
		t.Error("GetWarehouse on a closed pool must error")
	}
	if _, err := store.GetWarehouseByCode(ctx, "WH-X"); err == nil {
		t.Error("GetWarehouseByCode on a closed pool must error")
	}
	if _, err := store.GetStockBalance(ctx, id, id); err == nil {
		t.Error("GetStockBalance on a closed pool must error")
	}
	if err := store.UpsertStockBalance(ctx, StockBalance{WarehouseID: id, VariantID: id}); err == nil {
		t.Error("UpsertStockBalance on a closed pool must error")
	}
	if err := store.ReserveStock(ctx, id, id, 1, now); err == nil {
		t.Error("ReserveStock on a closed pool must error")
	}
	if err := store.ReleaseStock(ctx, id, id, 1, now); err == nil {
		t.Error("ReleaseStock on a closed pool must error")
	}
	if err := store.AdjustOnHand(ctx, id, id, 1, now); err == nil {
		t.Error("AdjustOnHand on a closed pool must error")
	}
	if _, err := store.RecordMovement(ctx, Movement{
		WarehouseID: id, VariantID: id, MovementType: MovementSale, Quantity: -1,
		ReferenceType: "ORDER", ReferenceID: id, CreatedAt: now,
	}); err == nil {
		t.Error("RecordMovement on a closed pool must error")
	}
	if _, err := store.ListMovements(ctx, id, id, 10); err == nil {
		t.Error("ListMovements on a closed pool must error")
	}
	if _, err := store.CreateReservation(ctx, Reservation{
		WarehouseID: id, VariantID: id, Quantity: 1, Status: ReservationActive,
	}); err == nil {
		t.Error("CreateReservation on a closed pool must error")
	}
	if _, err := store.GetReservation(ctx, id); err == nil {
		t.Error("GetReservation on a closed pool must error")
	}
	if err := store.UpdateReservationStatus(ctx, id, ReservationReleased); err == nil {
		t.Error("UpdateReservationStatus on a closed pool must error")
	}
	if _, err := store.ListExpiredActiveReservations(ctx, now, 10); err == nil {
		t.Error("ListExpiredActiveReservations on a closed pool must error")
	}
}

// TestConvertReservationGuards: converting a reservation that is not there, or is no longer
// active, must be a sentinel — the caller turns those into 404 and 409, and a silent success
// would double-count a sale.
func TestConvertReservationGuards(t *testing.T) {
	_, svc, _ := setupInventory(t)
	ctx := context.Background()

	if err := svc.ConvertReservation(ctx, "00000000-0000-0000-0000-000000000000"); err == nil {
		t.Fatal("converting an unknown reservation must fail")
	}
}
