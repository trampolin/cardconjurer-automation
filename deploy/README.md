# Docker deployment

Runs the web UI (`serve`) in a container. Requires Docker with Compose v2.

```
make start   # build if needed, start in the background, prints the URL
make stop    # stop and remove the container (keeps the cache volume)
make logs    # follow the logs
make build   # build the image only
```

- URL: http://127.0.0.1:8080 (published on localhost only; the API has no authentication).
- Files: the host `./projects` is mounted at the same absolute path inside the
  container, so the PNG paths in the MPC XML are valid on the host. The container
  runs as your user (`UID`/`GID` set by the Makefile), so files are owned by you.
- Scryfall cache: named volume `scryfall-cache` (compose project `deploy`, so
  `deploy_scryfall-cache`), mounted at `/cache`. `make stop` never removes it.
  To delete it manually, with the container stopped: `docker volume rm deploy_scryfall-cache`
  (check the name with `docker volume ls`).
- Stopping waits up to 45 s (30 s job cancel + 10 s HTTP shutdown) so a running job can end cleanly.
- Run compose through `make`: it sets `PROJECTS_DIR`, `UID` and `GID`; without them
  compose fails with "run via make".
- The checkout path must not contain `$` (compose would interpolate it).
