//go:build android

package rng

// runTickFeeder defines whether the tick feeder is started. Its constant
// wakeups drain the battery and the OS feeder already provides enough entropy.
const runTickFeeder = false
