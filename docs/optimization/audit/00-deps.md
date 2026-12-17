# Hub 包依赖图 (go list -deps, 2026-12-18)

## 正向 (pkg -> 依赖的 hub 包)
```
hub                    -> internal/cli
internal/atomicio      -> (无)
internal/bundle        -> internal/config, internal/root
internal/canary        -> (无)
internal/cas           -> internal/config, internal/root
internal/cli           -> internal/atomicio, internal/bundle, internal/canary, internal/cas, internal/conflict, internal/doctor, internal/domain, internal/export, internal/gc, internal/gen, internal/hubinit, internal/integration, internal/kbindex, internal/kbvec, internal/machine, internal/mcp, internal/memseal, internal/project, internal/root, internal/session, internal/skillpipe, internal/status, internal/synclayer, internal/update, internal/version
internal/config        -> internal/atomicio, internal/tomlmini
internal/conflict      -> internal/config, internal/root
internal/doctor        -> internal/atomicio, internal/cas, internal/config, internal/gen, internal/kbindex, internal/manifest, internal/root, internal/session, internal/synclayer, internal/uplock
internal/domain        -> internal/pathsec, internal/root
internal/export        -> internal/root, internal/version
internal/gc            -> internal/atomicio, internal/cas, internal/gen, internal/root
internal/gen           -> (无)
internal/hubinit       -> internal/atomicio, internal/config, internal/root, internal/synclayer, internal/tomlmini, internal/version
internal/integration   -> internal/gen, internal/manifest, internal/root, internal/upcache
internal/kbindex       -> internal/root
internal/kbvec         -> internal/kbindex, internal/root, internal/version
internal/machine       -> internal/config, internal/gen, internal/root, internal/version
internal/manifest      -> (无)
internal/mcp           -> internal/atomicio, internal/cas, internal/conflict, internal/doctor, internal/domain, internal/integration, internal/kbindex, internal/machine, internal/pathsec, internal/project, internal/root, internal/session, internal/update, internal/version
internal/memseal       -> internal/atomicio, internal/kbindex, internal/root
internal/pathsec       -> (无)
internal/project       -> internal/atomicio, internal/config, internal/pathsec, internal/root, internal/tomlmini, internal/version
internal/root          -> internal/tomlmini
internal/session       -> internal/config, internal/root
internal/skillpipe     -> internal/atomicio, internal/config, internal/domain, internal/root
internal/status        -> internal/doctor, internal/kbindex, internal/machine, internal/root, internal/version
internal/synclayer     -> internal/root
internal/tomlmini      -> (无)
internal/upcache       -> (无)
internal/update        -> internal/integration, internal/manifest, internal/root, internal/upcache, internal/uplock
internal/uplock        -> (无)
internal/version       -> (无)
```
## 反向 (pkg <- 被谁依赖)
```
internal/atomicio      <- internal/cli, internal/config, internal/doctor, internal/gc, internal/hubinit, internal/mcp, internal/memseal, internal/project, internal/skillpipe
internal/bundle        <- internal/cli
internal/canary        <- internal/cli
internal/cas           <- internal/cli, internal/doctor, internal/gc, internal/mcp
internal/cli           <- hub
internal/config        <- internal/bundle, internal/cas, internal/conflict, internal/doctor, internal/hubinit, internal/machine, internal/project, internal/session, internal/skillpipe
internal/conflict      <- internal/cli, internal/mcp
internal/doctor        <- internal/cli, internal/mcp, internal/status
internal/domain        <- internal/cli, internal/mcp, internal/skillpipe
internal/export        <- internal/cli
internal/gc            <- internal/cli
internal/gen           <- internal/cli, internal/doctor, internal/gc, internal/integration, internal/machine
internal/hubinit       <- internal/cli
internal/integration   <- internal/cli, internal/mcp, internal/update
internal/kbindex       <- internal/cli, internal/doctor, internal/kbvec, internal/mcp, internal/memseal, internal/status
internal/kbvec         <- internal/cli
internal/machine       <- internal/cli, internal/mcp, internal/status
internal/manifest      <- internal/doctor, internal/integration, internal/update
internal/mcp           <- internal/cli
internal/memseal       <- internal/cli
internal/pathsec       <- internal/domain, internal/mcp, internal/project
internal/project       <- internal/cli, internal/mcp
internal/root          <- internal/bundle, internal/cas, internal/cli, internal/conflict, internal/doctor, internal/domain, internal/export, internal/gc, internal/hubinit, internal/integration, internal/kbindex, internal/kbvec, internal/machine, internal/mcp, internal/memseal, internal/project, internal/session, internal/skillpipe, internal/status, internal/synclayer, internal/update
internal/session       <- internal/cli, internal/doctor, internal/mcp
internal/skillpipe     <- internal/cli
internal/status        <- internal/cli
internal/synclayer     <- internal/cli, internal/doctor, internal/hubinit
internal/tomlmini      <- internal/config, internal/hubinit, internal/project, internal/root
internal/upcache       <- internal/integration, internal/update
internal/update        <- internal/cli, internal/mcp
internal/uplock        <- internal/doctor, internal/update
internal/version       <- internal/cli, internal/export, internal/hubinit, internal/kbvec, internal/machine, internal/mcp, internal/project, internal/status
```