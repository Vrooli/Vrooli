# Pumpkin WASM lifecycle canary

This plugin requests no Pumpkin permissions. Its load and unload callbacks
write distinct messages to the server log.

Build it with Rust 1.100.0 and its `wasm32-wasip2` target. Use the
`pumpkin-plugin-api` crate from the exact [Pumpkin release source revision](https://github.com/Pumpkin-MC/Pumpkin/tree/eda69440e6369c5f8a05c3f69fc809c40dab93a6).
The build used this `Cargo.toml` alongside the supplied `src/lib.rs`,
with the SDK checkout path substituted.

```toml
[package]
name = "vrooli-production-canary"
version = "0.1.0"
edition = "2024"

[lib]
crate-type = ["cdylib"]

[dependencies]
pumpkin-plugin-api = { path = "/path/to/Pumpkin/crates/pumpkin-plugin-api" }
tracing = "=0.1.44"
```

```sh
cargo build --release --target wasm32-wasip2
```

The output is `target/wasm32-wasip2/release/vrooli_production_canary.wasm`.
Use the [managed Pumpkin guide](../../../../resources/pumpkin/README.md)
to install it with the local trust name `vrooli-production-canary`. The
server should report that name and version in `plugin list`.
