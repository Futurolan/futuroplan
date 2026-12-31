// Icon library of the markers, readable at 16 px. The names are known by the
// server too (internal/api/plans.go).
const solid = 'fill="currentColor" stroke="none"'

export const icons: Record<string, { label: string; svg: string }> = {
  core: {
    label: 'Cœur',
    svg: `<path d="M12 12V4M12 12v8M12 12 5 8M12 12l7 4M12 12l7-4M12 12l-7 4"/><g ${solid}><circle cx="12" cy="12" r="3.4"/><circle cx="12" cy="3.6" r="2.1"/><circle cx="12" cy="20.4" r="2.1"/><circle cx="4.7" cy="7.8" r="2.1"/><circle cx="19.3" cy="16.2" r="2.1"/><circle cx="19.3" cy="7.8" r="2.1"/><circle cx="4.7" cy="16.2" r="2.1"/></g>`,
  },
  distribution: {
    label: 'Distribution',
    svg: `<path d="M12 5v13M4.5 18v-5.5h15V18"/><g ${solid}><circle cx="12" cy="4.5" r="2.9"/><circle cx="4.5" cy="19" r="2.7"/><circle cx="12" cy="19" r="2.7"/><circle cx="19.5" cy="19" r="2.7"/></g>`,
  },
  access: {
    label: 'Accès',
    svg: `<rect x="2" y="6.5" width="20" height="11" rx="1.5"/><path d="M6.8 10.3v3.4M10.3 10.3v3.4M13.7 10.3v3.4M17.2 10.3v3.4"/>`,
  },
  'access-poe': {
    label: 'Accès PoE',
    svg: `<rect x="2" y="11.5" width="20" height="10" rx="1.5"/><path d="M6.8 15v3M10.3 15v3M13.7 15v3M17.2 15v3"/><path ${solid} d="M13.8 0 8.4 5.6h3.2L10.2 10l5.6-5.8h-3.3z"/>`,
  },
  servers: {
    label: 'Serveurs',
    svg: `<rect x="2.5" y="3" width="19" height="7.8" rx="1.2"/><rect x="2.5" y="13.2" width="19" height="7.8" rx="1.2"/><path d="M11.5 6.9h6M11.5 17.1h6"/><g ${solid}><circle cx="7" cy="6.9" r="1.5"/><circle cx="7" cy="17.1" r="1.5"/></g>`,
  },
  ap: {
    label: 'Borne wifi',
    svg: `<path d="M2 9.6a14.2 14.2 0 0 1 20 0M5.5 13.3a9.2 9.2 0 0 1 13 0M9 16.8a4.3 4.3 0 0 1 6 0"/><circle ${solid} cx="12" cy="20" r="1.8"/>`,
  },
  controller: {
    label: 'Contrôleur wifi',
    svg: `<rect x="2.5" y="14.5" width="19" height="7" rx="1.2"/><path d="M5.8 6a8.8 8.8 0 0 1 12.4 0M8.7 9a4.7 4.7 0 0 1 6.6 0"/><circle ${solid} cx="12" cy="11.6" r="1.5"/>`,
  },
  firewall: { label: 'Firewall', svg: '<path d="M12 2.5 20 5.4v6.1c0 4.8-3.3 8.2-8 10-4.7-1.8-8-5.2-8-10V5.4z"/>' },
  tv: { label: 'TV', svg: '<rect x="2.2" y="4" width="19.6" height="13" rx="1.5"/><path d="M8 20.8h8"/>' },
  camera: {
    label: 'Caméra IP',
    svg: `<rect x="1.8" y="6" width="13.6" height="12" rx="2"/><path d="m15.4 10.4 6.4-3.4v10l-6.4-3.4"/><circle ${solid} cx="6.6" cy="10.6" r="1.7"/>`,
  },
  generic: { label: 'Générique', svg: `<rect x="3.5" y="3.5" width="17" height="17" rx="3"/><circle ${solid} cx="12" cy="12" r="2.4"/>` },
}

export function iconSVG(name: string): string {
  return `<svg class="device-icon" viewBox="0 0 24 24" aria-hidden="true">${(icons[name] ?? icons['generic'])?.svg ?? ''}</svg>`
}
