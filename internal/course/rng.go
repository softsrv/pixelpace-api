package course

// rng is a small deterministic random number generator (SplitMix64).
//
// The generator never uses math/rand, floating point or map iteration order,
// so the same seed produces the same numbers on every platform and Go version.
// Every stage and feature takes its own stream from stream(), keyed by a
// label: adding a stage, or drawing one more number inside a stage, does not
// shift the numbers any other stage sees.
type rng struct {
	state uint64
}

func mix64(z uint64) uint64 {
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// hashLabel is FNV-1a over the label's bytes.
func hashLabel(label string) uint64 {
	h := uint64(0xcbf29ce484222325)
	for i := 0; i < len(label); i++ {
		h ^= uint64(label[i])
		h *= 0x100000001b3
	}
	return h
}

// stream returns the stream for label under seed.
func stream(seed uint64, label string) *rng {
	return &rng{state: mix64(seed ^ mix64(hashLabel(label)))}
}

// fork derives an independent child stream, e.g. one per village.
func (r *rng) fork(label string) *rng {
	return &rng{state: mix64(r.next() ^ hashLabel(label))}
}

func (r *rng) next() uint64 {
	r.state += 0x9e3779b97f4a7c15
	return mix64(r.state)
}

// intn returns a number in [0, n). n <= 0 returns 0.
func (r *rng) intn(n int) int {
	if n <= 0 {
		return 0
	}
	return int(r.next() % uint64(n))
}

// between returns a number in [lo, hi], inclusive.
func (r *rng) between(lo, hi int) int {
	if hi <= lo {
		return lo
	}
	return lo + r.intn(hi-lo+1)
}

// chance is true pct times in 100.
func (r *rng) chance(pct int) bool {
	return r.intn(100) < pct
}

// pick returns an index into weights, chosen in proportion to the weights.
// It returns -1 when every weight is zero.
func (r *rng) pick(weights []int) int {
	total := 0
	for _, w := range weights {
		if w > 0 {
			total += w
		}
	}
	if total == 0 {
		return -1
	}
	n := r.intn(total)
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		if n < w {
			return i
		}
		n -= w
	}
	return -1
}

// pickOf returns one element of options, uniformly.
func pickOf[T any](r *rng, options []T) T {
	return options[r.intn(len(options))]
}

// noise is a stateless hash of a position: the same (seed, salt, x, y) always
// gives the same value regardless of the order tiles are visited in. It picks
// per-tile variety such as which grass tile to lay.
func noise(seed uint64, salt string, x, y int) uint64 {
	return mix64(seed ^ mix64(hashLabel(salt)^mix64(uint64(int64(x))<<32^uint64(uint32(int32(y))))))
}
