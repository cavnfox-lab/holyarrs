import { t } from '#lib/core/i18n/i18n.svelte.ts';
import { bytes } from '#lib/core/format.ts';

export type SpaceWait = { download_id?: number; name: string; behind?: string; short?: number; unknown?: boolean; unsupported?: boolean };

/** The plain line that says why a download waits for disk space. */
export function spaceLine(w: SpaceWait) {
	return [
		t(w.unsupported ? 'downloads.space.control' : w.unknown ? 'downloads.space.unknown' : 'downloads.space.wait'),
		w.behind ? t('downloads.space.behind', { name: w.behind }) : '',
		w.short ? t('downloads.space.short', { size: bytes(w.short) }) : ''
	].filter(Boolean).join(' ');
}
