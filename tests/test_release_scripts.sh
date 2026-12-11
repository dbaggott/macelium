# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root
# The release scripts' own tests, which build throwaway repos of their own.

test_release_scripts() {
  "$root/.github/test-release-scripts.sh" || fail "the release scripts' tests failed"
}
