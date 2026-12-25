// Shared dark patterned backdrop, the same studio pattern as the homepage.
// Signed-in pages and the client signing page draw these layers in their own shell.
// Pages outside that shell (sign in, create account, verify, turn account back on)
// render this component, and the styles in styles/backdrop.css make it visible.
export function PageBackdrop() {
  return (
    <div className="sa-backdrop" aria-hidden="true">
      <div className="sa-backdrop-studio" />
      <div className="sa-backdrop-linen" />
      <div className="sa-backdrop-guilloche" />
      <div className="sa-backdrop-vignette" />
    </div>
  );
}
