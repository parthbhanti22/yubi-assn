package tests

import "yubi-bond/src/gen"

type genRNG = gen.RNG

func newGenRNG(seed uint64) *gen.RNG { return gen.New(seed) }
