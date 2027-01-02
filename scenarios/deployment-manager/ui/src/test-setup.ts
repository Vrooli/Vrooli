import "@testing-library/jest-dom";
import { installJsdomTestEnvironment } from "@vrooli/api-base/testing";

installJsdomTestEnvironment();

// jsdom exposes the dialog element but does not implement modal visibility.
if (!HTMLDialogElement.prototype.showModal) {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
}
