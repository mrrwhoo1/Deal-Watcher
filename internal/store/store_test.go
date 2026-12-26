package store

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"dealwatcher/internal/filter"
)

// Concurrent writes and reads on one Store must not fail with SQLITE_BUSY.
func TestConcurrentReadWrite(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "deals.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			errs <- st.Insert(&filter.Listing{
				ListingID: fmt.Sprintf("id-%d", n),
				Title:     "Test phone",
				PriceText: "ZMW1000",
			})
		}(i)
		go func() {
			defer wg.Done()
			_, err := st.Recent(50)
			errs <- err
			_, err = st.Count()
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent DB access failed: %v", err)
		}
	}
	n, err := st.Count()
	if err != nil || n != 50 {
		t.Fatalf("expected 50 rows, got %d (err=%v)", n, err)
	}
}
