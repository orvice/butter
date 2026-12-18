import type { BarkDestinationFormValues } from './form'

/** Trims the form into the API input; the device key is handled separately. */
export function formValuesToInput(values: BarkDestinationFormValues) {
  return {
    key: values.key.trim(),
    name: values.name?.trim() ?? '',
    serverUrl: values.serverUrl?.trim() ?? '',
    outboundEnabled: values.outboundEnabled,
    group: values.group?.trim() ?? '',
    level: values.level?.trim() ?? '',
    sound: values.sound?.trim() ?? '',
    icon: values.icon?.trim() ?? '',
    url: values.url?.trim() ?? '',
  }
}
