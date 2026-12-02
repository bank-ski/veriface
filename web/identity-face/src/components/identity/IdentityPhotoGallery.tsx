import { useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { IdentityFacePhotos, IdentityHistoryPhoto } from '../../../../shared/src/verification/models/identityProfile';

type Photo = IdentityFacePhotos['photos'][number] | IdentityHistoryPhoto;
const imageSource = (photo: Photo) => `data:${photo.mime_type};base64,${photo.base64}`;

export function IdentityPhotoGallery({ userId, photos, onClose }: { userId: string; photos: Photo[]; onClose?: () => void }) {
  const { t } = useTranslation();
  const [selected, setSelected] = useState<Photo | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const panel = useRef<HTMLElement>(null);
  const labelId = useId();
  const previewId = useId();
  useEffect(() => { panel.current?.scrollIntoView({ behavior: 'smooth', block: 'start' }); }, []);
  useEffect(() => {
    if (selected && !dialog.current?.open) dialog.current?.showModal();
    if (!selected && dialog.current?.open) dialog.current.close();
  }, [selected]);
  return <section ref={panel} className="identity-test__panel identity-test__photos" aria-labelledby={labelId}>
    <div className="identity-test__row">
      <h2 id={labelId}>{t(onClose ? 'identityTest.historyImages' : 'identityTest.photosTitle')}</h2>
      <span className="identity-test__status">{t('identityTest.photosCount', { count: photos.length })}</span>
      {onClose && <button type="button" className="identity-test__secondary" onClick={onClose}>{t('identityTest.close')}</button>}
    </div>
    <p>{t('identityTest.target', { id: userId })}</p>
    {!photos.length ? <p role="status">{t('identityTest.photosEmpty')}</p> : <>
      {!onClose && photos.length === 1 && <p>{t('identityTest.photosLegacy')}</p>}
      <div className="identity-test__photo-grid">
        {photos.map(photo => <figure key={photo.type}>
          <button type="button" className="identity-test__photo-button" onClick={() => setSelected(photo)}
            aria-label={t('identityTest.photoView', { name: t(`identityTest.photoTypes.${photo.type}`) })}>
            <img src={imageSource(photo)} alt={t(`identityTest.photoTypes.${photo.type}`)} />
          </button>
          <figcaption>{t(`identityTest.photoTypes.${photo.type}`)}</figcaption>
        </figure>)}
      </div>
      <p className="identity-test__hint">{t('identityTest.photosHint')}</p>
    </>}
    <dialog ref={dialog} className="identity-test__photo-dialog" aria-labelledby={previewId}
      onClose={() => setSelected(null)} onClick={event => { if (event.target === event.currentTarget) setSelected(null); }}>
      <div className="identity-test__row">
        <h2 id={previewId}>{selected ? t(`identityTest.photoTypes.${selected.type}`) : t('identityTest.photosTitle')}</h2>
        <button type="button" className="identity-test__secondary" onClick={() => setSelected(null)}>{t('identityTest.photoClose')}</button>
      </div>
      {selected && <img src={imageSource(selected)} alt={t(`identityTest.photoTypes.${selected.type}`)} />}
    </dialog>
  </section>;
}
