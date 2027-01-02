// Use the lifecycle's build identity, health checks and same-origin API proxy.
async function start() {
  const { startScenarioServer } = await import('@vrooli/api-base/server');
  return startScenarioServer({
    uiPort: process.env.UI_PORT,
    apiPort: process.env.API_PORT,
    distDir: './dist',
    serviceName: 'api-library',
  });
}

start().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
