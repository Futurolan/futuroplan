// Logos of the makers, kept in the project: the application works without the
// Internet. Where they come from: assets/brands/README.md.
const files = import.meta.glob<string>('./assets/brands/*.svg', { eager: true, query: '?url&no-inline', import: 'default' })

/**
 * How each maker may be written, once in lower case with single spaces.
 * The first that matches wins: "Cisco Meraki" is a Meraki, "HPE Aruba" an Aruba.
 */
const makers: [key: string, ...written: string[]][] = [
  ['meraki', 'meraki'],
  ['aruba', 'aruba'],
  ['juniper', 'juniper'],
  ['arista', 'arista'],
  ['cisco', 'cisco'],
  ['alcatel-lucent', 'alcatel lucent', 'alcatel', 'lucent', 'ale'],
  ['allied-telesis', 'allied telesis', 'allied telesyn'],
  ['avaya', 'avaya'],
  ['axis', 'axis'],
  ['cambium', 'cambium'],
  ['check-point', 'check point', 'checkpoint'],
  ['d-link', 'd link', 'dlink'],
  ['dahua', 'dahua'],
  ['dell', 'dell', 'dell emc', 'force10'],
  ['draytek', 'draytek'],
  ['extreme', 'extreme networks', 'extreme'],
  ['f5', 'f5'],
  ['fortinet', 'fortinet', 'fortigate'],
  ['hikvision', 'hikvision'],
  ['hpe', 'hpe', 'hewlett packard enterprise'],
  ['hp', 'hp', 'hewlett packard', 'procurve'],
  ['huawei', 'huawei'],
  ['linksys', 'linksys'],
  ['mikrotik', 'mikrotik'],
  ['netgear', 'netgear'],
  ['nokia', 'nokia'],
  ['opnsense', 'opnsense'],
  ['palo-alto', 'palo alto', 'paloalto'],
  ['pfsense', 'pfsense'],
  ['reolink', 'reolink'],
  ['sonicwall', 'sonicwall'],
  ['sophos', 'sophos'],
  ['tp-link', 'tp link', 'tplink'],
  ['ubiquiti', 'ubiquiti', 'unifi', 'ubnt'],
  ['watchguard', 'watchguard'],
  ['zte', 'zte'],
  ['zyxel', 'zyxel'],
]

/** Every maker with a logo. */
export const brands = makers.map(([key]) => key)

/** The maker for what was typed: "Arista Networks", "D-Link", "dlink"... */
export function brandOf(vendor: string): string | undefined {
  const text = ` ${vendor.toLowerCase().split(/[^\p{L}\p{N}]+/u).filter(Boolean).join(' ')} `
  return makers.find(([, ...written]) => written.some((w) => text.includes(` ${w} `)))?.[0]
}

/** Address of the logo. Those with dark parts have another one for the dark theme. */
export function logoOf(brand: string, dark: boolean): string | undefined {
  return (dark ? files[`./assets/brands/${brand}-dark.svg`] : undefined) ?? files[`./assets/brands/${brand}.svg`]
}
