MINOR

* A pool file may give a repository its own images in `[[repository]]` tables: `name` (`owner/name`), `image`, and optional `dev_image`, `dev_registry_id` and `review_cpu` (its reviews run on CPU pods, never a card). A request may name its repository, and the grant names it when the pod has that repository's image. Without a table every request gets the images it got before. An older pool refuses a file with a table: update the pool before the file holds one.
* An idle pod goes only to a request for its image, and a waiting review removes another image's longest-idle review pod when there is no free place.
* A landing takes over a waiting pod, or a kept rental failure, only of its own repository.
* `pod-pool lease` takes `--repository owner/name`, and says when its pod has the pool's default image.
