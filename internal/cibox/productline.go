package cibox

// ProductBoxesLine is what a central Droplet's start says once the Droplet is ready and before it sees to the product
// boxes. The Monitor reads it from the Start's log: from then on a Stop is the usual one, and the Start is not ended.
const ProductBoxesLine = "central Droplet ready: starting the product boxes"
