//go:build android

package crew

// connectQueueSize is lower than the terminal default to save memory and to not delay
// DNS and pings. It allows for about 60 Mbit/s at a round trip time of 200 ms.
const connectQueueSize = 1024
