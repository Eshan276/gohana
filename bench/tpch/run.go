package tpch

// Run drives the end-to-end TPC-H Q1/Q6 benchmark. Convenience wrapper around
// NewDriver + Run.
func Run(scale float64, pgConn string) error {
	d, err := NewDriver(scale, pgConn)
	if err != nil {
		return err
	}
	return d.Run()
}
