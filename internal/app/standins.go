package app

// bootstrapCheckout is setup's last step, which a test build stands in for,
// so that the tests of the rest do not bootstrap.
var bootstrapCheckout = (*Session).Bootstrap
