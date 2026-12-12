export function init(sdk) {
  if (!sdk.SectionSubnav || !sdk.useState) {
    throw new Error("TonkaGoAI requires Studio section tabs");
  }
  const sections = [
    { key: "overview", label: "Übersicht", icon: "auto_awesome", route: "/admin/plugins/ai" },
    { key: "providers", label: "Anbieter", icon: "settings", route: "/admin/plugins/ai/providers" },
    { key: "translate", label: "Übersetzung", icon: "translate", route: "/admin/plugins/ai/translate" },
    { key: "generate", label: "Seitenbau", icon: "auto_awesome", route: "/admin/plugins/ai/generate" },
    { key: "checks", label: "Seitenprüfung", icon: "fact_check", route: "/admin/plugins/ai/checks" },
    { key: "automations", label: "Automatisierungen", icon: "bolt", route: "/admin/plugins/ai/automations" },
  ];

  function AIPage() {
    const [active, setActive] = sdk.useState("overview");
    const section = sections.find((item) => item.key === active);
    return sdk.h(sdk.Fragment, null,
      sdk.h(sdk.SectionSubnav, {
        items: sections, activeKey: active, onSelect: setActive,
        ariaLabel: "KI", controlsId: "ai-section-panel",
      }),
      sdk.h("div", { id: "ai-section-panel", role: "tabpanel" },
        sdk.h("iframe", {
          title: section.label, src: section.route,
          sandbox: "allow-same-origin allow-scripts allow-forms allow-downloads",
          style: { width: "100%", minHeight: "65vh", border: 0 },
        })),
    );
  }

  sdk.registerTab({ kind: "ai-admin", title: "KI", render: () => sdk.h(AIPage) });
  sdk.registerNav({
    key: "ai-admin", label: "KI", icon: "auto_awesome",
    module: "ai-admin", replacesPlugin: "ai", sidebar: true,
  });

  // Context menu entries for documents, assets and objects
  sdk.registerContextMenu({
    kind: "document",
    label: "Mit KI übersetzen",
    action: (node) => {
      // Open the translate page with the document pre-selected
      window.location.href = "/admin/plugins/ai/translate?doc=" + node.id;
    },
  });

  sdk.registerContextMenu({
    kind: "document",
    label: "Mit KI generieren",
    action: (node) => {
      // Open the generate page
      window.location.href = "/admin/plugins/ai/generate";
    },
  });

  sdk.registerContextMenu({
    kind: "object",
    label: "KI-Aktionen",
    action: (node) => {
      // For now, just open the AI admin page
      window.location.href = "/admin/plugins/ai";
    },
  });
}