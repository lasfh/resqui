import assert from "node:assert/strict";
import { test } from "node:test";
import {
  aoMudarStatusAtualizacao,
  notificarStatusAtualizacao,
  urlDeReleaseSegura,
  type UpdateStatus,
} from "../../src/lib/api-update.ts";

test("urlDeReleaseSegura aceita apenas https sem credenciais", () => {
  assert.equal(
    urlDeReleaseSegura("https://github.com/lasfh/resqui/releases/tag/v0.2.0"),
    "https://github.com/lasfh/resqui/releases/tag/v0.2.0",
  );
  assert.equal(
    urlDeReleaseSegura("http://github.com/lasfh/resqui/releases/latest"),
    null,
  );
  assert.equal(urlDeReleaseSegura("javascript:alert(1)"), null);
  assert.equal(
    urlDeReleaseSegura("https://user:pass@github.com/lasfh/resqui"),
    null,
  );
  assert.equal(urlDeReleaseSegura("invalida"), null);
  assert.equal(urlDeReleaseSegura(undefined), null);
});

test("notificarStatusAtualizacao entrega o evento aos ouvintes", () => {
  const prevWindow = globalThis.window;
  const target = new EventTarget();
  Object.defineProperty(globalThis, "window", {
    value: target,
    configurable: true,
    writable: true,
  });
  try {
    const recebidos: UpdateStatus[] = [];
    const off = aoMudarStatusAtualizacao((s) => recebidos.push(s));
    const status: UpdateStatus = {
      currentVersion: "0.1.0",
      enabled: true,
      available: true,
      managed: false,
      updateAvailable: true,
      latestVersion: "0.2.0",
    };
    notificarStatusAtualizacao(status);
    off();
    notificarStatusAtualizacao({ ...status, latestVersion: "0.3.0" });
    assert.deepEqual(recebidos, [status]);
  } finally {
    Object.defineProperty(globalThis, "window", {
      value: prevWindow,
      configurable: true,
      writable: true,
    });
  }
});
