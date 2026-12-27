MINOR

* A pool file may give a repository its own images in `[[repository]]` tables: `name` (`owner/name`), `image`, and optional `dev_image`, `dev_registry_id` and `review_cpu` (its reviews run on CPU pods, never a card). A request may name its repository, and the grant names it when the pod has that repository's image. Without a table every request gets the images it got before. An older pool refuses a file with a table: update the pool before the file holds one.
* A repository with a table has review pods of its own; repositories without one, and requests that name none, share the default pods. A waiting review with no free place removes the longest-idle review pod it cannot use (another repository, image, or a card pod for a CPU review).
* A pod goes only to a request for the image it was rented from, so after the default image changes an older pod is not granted.
* A `dev_image` without a `dev_registry_id` is rented with no credential, also when it is named as the default one.
* A malformed image reference in a repository table, or the box file's `pods.image` or `pods.dev_image`, is refused.
* A landing takes over a waiting pod, or a kept rental failure, only of its own repository.
* `pod-pool lease` takes `--repository owner/name`, and says when its pod has the pool's default image.
