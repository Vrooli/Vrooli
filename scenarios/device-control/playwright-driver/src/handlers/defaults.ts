import * as handlers from './index';

/** Each server and isolated fixture gets the same instruction set. */
export function createHandlerRegistry(): handlers.HandlerRegistry {
  const registry = new handlers.HandlerRegistry();
  registry.register(new handlers.NavigationHandler());
  registry.register(new handlers.InteractionHandler());
  registry.register(new handlers.WaitHandler());
  registry.register(new handlers.AssertionHandler());
  registry.register(new handlers.ConditionalHandler());
  registry.register(new handlers.ExtractionHandler());
  registry.register(new handlers.ScreenshotHandler());
  registry.register(new handlers.ScrollHandler());
  registry.register(new handlers.UploadHandler());
  registry.register(new handlers.DownloadHandler());
  registry.register(new handlers.FrameHandler());
  registry.register(new handlers.SelectHandler());
  registry.register(new handlers.KeyboardHandler());
  registry.register(new handlers.CookieStorageHandler());
  registry.register(new handlers.ServiceWorkerHandler());
  registry.register(new handlers.GestureHandler());
  registry.register(new handlers.TabHandler());
  registry.register(new handlers.NetworkHandler());
  registry.register(new handlers.DeviceHandler());
  return registry;
}
