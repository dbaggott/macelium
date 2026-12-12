package app

// setUpFrom sets this Mac up from the checkout setup found, which a test
// build stands in for, so that the tests of finding it set nothing up.
var setUpFrom = (*setup).setUpFromCheckout
