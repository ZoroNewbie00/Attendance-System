/** @type {import('tailwindcss').Config} */
export default {
	content: ['./src/**/*.{html,js,svelte,ts}'],
	theme: {
		extend: {
			colors: {
				// AttendSync Design System
				primary: {
					50: '#EEF2FF',
					100: '#E0E7FF',
					200: '#C7D2FE',
					300: '#A5B4FC',
					400: '#818CF8',
					500: '#6366F1',
					600: '#4F46E5',
					700: '#4338CA',
					800: '#3730A3',  // PRIMARY — Deep Indigo
					900: '#312E81',
					950: '#1E1B4B',
				},
				accent: {
					50: '#F5F3FF',
					100: '#EDE9FE',
					200: '#DDD6FE',
					300: '#C4B5FD',
					400: '#A78BFA',
					500: '#8B5CF6',
					600: '#7C3AED',  // ACCENT — Electric Violet
					700: '#6D28D9',
					800: '#5B21B6',
					900: '#4C1D95',
				},
				success: {
					50: '#ECFDF5',
					100: '#D1FAE5',
					200: '#A7F3D0',
					300: '#6EE7B7',
					400: '#34D399',
					500: '#10B981',
					600: '#059669',  // SUCCESS — Emerald
					700: '#047857',
					800: '#065F46',
				},
				warning: {
					50: '#FFFBEB',
					100: '#FEF3C7',
					400: '#FBBF24',
					500: '#F59E0B',
					600: '#D97706',  // WARNING — Amber
					700: '#B45309',
				},
				danger: {
					50: '#FFF1F2',
					100: '#FFE4E6',
					400: '#FB7185',
					500: '#F43F5E',
					600: '#E11D48',  // DANGER — Rose
					700: '#BE123C',
				},
				surface: {
					bg: '#F8FAFC',
					card: '#FFFFFF',
					border: '#E2E8F0',
				},
				text: {
					primary: '#1E293B',
					secondary: '#64748B',
					muted: '#94A3B8',
				},
			},
			fontFamily: {
				sans: ['Inter', 'system-ui', '-apple-system', 'sans-serif'],
				mono: ['JetBrains Mono', 'Fira Code', 'monospace'],
			},
			animation: {
				'pulse-ring': 'pulse-ring 2s cubic-bezier(0.4, 0, 0.6, 1) infinite',
				'slide-up': 'slide-up 0.3s ease-out',
				'fade-in': 'fade-in 0.2s ease-out',
				'countdown': 'countdown linear forwards',
				'check-bounce': 'check-bounce 0.5s ease-out',
			},
			keyframes: {
				'pulse-ring': {
					'0%, 100%': { opacity: '1' },
					'50%': { opacity: '0.5' },
				},
				'slide-up': {
					'0%': { transform: 'translateY(100%)', opacity: '0' },
					'100%': { transform: 'translateY(0)', opacity: '1' },
				},
				'fade-in': {
					'0%': { opacity: '0' },
					'100%': { opacity: '1' },
				},
				'countdown': {
					'0%': { 'stroke-dashoffset': '0' },
					'100%': { 'stroke-dashoffset': '283' },
				},
				'check-bounce': {
					'0%': { transform: 'scale(0)' },
					'50%': { transform: 'scale(1.2)' },
					'100%': { transform: 'scale(1)' },
				},
			},
			borderRadius: {
				'xl': '1rem',
				'2xl': '1.5rem',
			},
			boxShadow: {
				'card': '0 1px 3px 0 rgb(0 0 0 / 0.06), 0 1px 2px -1px rgb(0 0 0 / 0.06)',
				'card-hover': '0 4px 6px -1px rgb(0 0 0 / 0.08), 0 2px 4px -2px rgb(0 0 0 / 0.05)',
				'modal': '0 20px 25px -5px rgb(0 0 0 / 0.1), 0 8px 10px -6px rgb(0 0 0 / 0.1)',
			},
		},
	},
	plugins: [],
};
