PATCH
`get` with the bucket key says `not found` for an object that is not there, as it does with a token file. The landing daemon reads those words as "no such object", so a requested full run now starts for a commit with no pass on record, and a release that needs a full pass says that none is on record. A missing bucket, a refused read and a store that does not answer are still failures.
