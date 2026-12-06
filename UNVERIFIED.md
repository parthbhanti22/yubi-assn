# Not verified in the build environment (verify these first thing)

The code was written and tested in a Linux sandbox with Go 1.22.2, 1 CPU, and **no Docker**.

- [ ] `docker build` and `make run` have never been executed. Run `make run` and `make docker-test`.
- [ ] The Dockerfile pins `golang:1.22.10-bookworm` by tag. Confirm the tag pulls, then pin the digest
      (see the TODO at the top of the Dockerfile).
- [ ] `scripts/verify.sh` has not been run end to end (it needs Docker). Run `make verify` from a clean clone.
- [ ] Worker scaling (1/2/4/8) was only measured on a 1-CPU sandbox, so scaling is not demonstrated yet.
      `make run` on your machine produces the real table for `SUBMISSION.md` section 6.
- [ ] Behaviour on arm64 (Apple Silicon) is untested. The code avoids fused multiply-add, but confirm
      `go test ./...` passes there.
- [x] ~~Day-count reference values~~: cross-checked against QuantLib 1.44 (`make xcheck`): see README.
- [ ] Re-run `make xcheck` on your machine if you want to reproduce the QuantLib comparison
      (needs `pip install QuantLib`; it is not part of the graded run).
