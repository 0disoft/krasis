import { mount } from 'svelte';
import App from './App.svelte';
import NativeApp from './NativeApp.svelte';
import '@fontsource-variable/geist';
import '@fontsource-variable/noto-sans-kr';
import './styles.css';
mount(import.meta.env.MODE === 'native' ? NativeApp : App, { target: document.getElementById('app') });
