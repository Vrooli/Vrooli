
use pumpkin_plugin_api::{Context, Plugin, PluginMetadata, register_plugin};

struct ProductionCanary;

impl Plugin for ProductionCanary {
    fn new() -> Self {
        Self
    }

    fn metadata(&self) -> PluginMetadata {
        PluginMetadata {
            name: "vrooli-production-canary".into(),
            version: env!("CARGO_PKG_VERSION").into(),
            authors: vec!["Vrooli".into()],
            description: "Verifies the Pumpkin plugin lifecycle.".into(),
            dependencies: vec![],
            permissions: vec![],
        }
    }

    fn on_load(&self, _context: Context) -> Result<(), String> {
        tracing::info!("Vrooli production canary loaded");
        Ok(())
    }

    fn on_unload(&self, _context: Context) -> Result<(), String> {
        tracing::info!("Vrooli production canary unloaded");
        Ok(())
    }
}

register_plugin!(ProductionCanary);
