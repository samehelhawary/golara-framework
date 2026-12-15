import { useEffect } from 'react';

const widths = { sm: 'sm:max-w-sm', md: 'sm:max-w-md', lg: 'sm:max-w-lg', xl: 'sm:max-w-xl', '2xl': 'sm:max-w-2xl' };

/** A dialog over the page; Escape or a click outside calls onClose. */
export default function Modal({ show = false, maxWidth = '2xl', closeable = true, onClose = () => {}, children }) {
    useEffect(() => {
        if (!show) return;
        const onKey = (e) => {
            if (e.key === 'Escape' && closeable) onClose();
        };
        document.addEventListener('keydown', onKey);
        document.body.style.overflow = 'hidden';
        return () => {
            document.removeEventListener('keydown', onKey);
            document.body.style.overflow = '';
        };
    }, [show, closeable, onClose]);

    if (!show) return null;
    return (
        <div className="fixed inset-0 overflow-y-auto px-4 py-6 sm:px-0 z-50 flex items-center" role="dialog" aria-modal="true">
            <div className="fixed inset-0 bg-gray-500/75 dark:bg-gray-900/75" onClick={() => closeable && onClose()} />
            <div className={'relative mb-6 bg-white dark:bg-gray-800 rounded-lg overflow-hidden shadow-xl sm:w-full sm:mx-auto ' + widths[maxWidth]}>
                {children}
            </div>
        </div>
    );
}
