// The services the user can sign in with: the controllers pass those
// .env configures. They are plain links, not Bridge visits: the browser
// leaves for the service.
export default function SocialButtons({ providers = [] }) {
    if (providers.length === 0) {
        return null;
    }
    return (
        <>
            <div className="my-6 flex items-center gap-3 text-xs uppercase text-gray-500 dark:text-gray-400">
                <span className="h-px flex-1 bg-gray-200 dark:bg-gray-700" />
                or
                <span className="h-px flex-1 bg-gray-200 dark:bg-gray-700" />
            </div>
            <div className="space-y-2">
                {providers.map((p) => (
                    <a key={p.name} href={`/auth/${p.name}/redirect`} className="flex w-full items-center justify-center px-4 py-2 bg-white dark:bg-gray-800 border border-gray-300 dark:border-gray-500 rounded-md font-semibold text-xs text-gray-700 dark:text-gray-300 uppercase tracking-widest shadow-sm hover:bg-gray-50 dark:hover:bg-gray-700 focus:outline-none focus:ring-2 focus:ring-indigo-500 focus:ring-offset-2 dark:focus:ring-offset-gray-800 transition ease-in-out duration-150">
                        Continue with {p.label}
                    </a>
                ))}
            </div>
        </>
    );
}
