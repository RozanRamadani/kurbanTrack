--
-- PostgreSQL database dump
--

\restrict ou0mnFbxYKoVsNFzMw8UjlL2cQss5vCES8kswEgdDrKNSUubTZEYWeKCHZLLNX0

BEGIN;

-- Reset baseline demo di dalam transaksi yang sama agar seluruh seed bersifat all-or-nothing.
TRUNCATE TABLE distribution_logs, distributions, animals, users RESTART IDENTITY CASCADE;

-- Dumped from database version 16.15 (Ubuntu 16.15-0ubuntu0.24.04.1)
-- Dumped by pg_dump version 16.15 (Ubuntu 16.15-0ubuntu0.24.04.1)

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Data for Name: animals; Type: TABLE DATA; Schema: public; Owner: student_task
--

INSERT INTO public.animals (id, code, species, sohibul_name, weight_kg, estimated_packages, allocated_packages, status, created_at) VALUES (3, 'SAPI-DEMO-02', 'sapi', 'Jamaah Masjid Al-Ikhlas', 390.00, 8, 0, 'registered', '2026-12-08 16:56:55.925856+07');
INSERT INTO public.animals (id, code, species, sohibul_name, weight_kg, estimated_packages, allocated_packages, status, created_at) VALUES (2, 'KAMBING-DEMO-01', 'kambing', 'Bapak Hendra Wijaya', 42.00, 5, 0, 'slaughtered', '2026-12-08 16:56:55.850553+07');
INSERT INTO public.animals (id, code, species, sohibul_name, weight_kg, estimated_packages, allocated_packages, status, created_at) VALUES (1, 'SAPI-DEMO-01', 'sapi', 'Keluarga H. Sulaiman', 420.50, 10, 2, 'slaughtered', '2026-12-08 16:56:55.784084+07');


--
-- Data for Name: users; Type: TABLE DATA; Schema: public; Owner: student_task
--

INSERT INTO public.users (id, name, email, password_hash, role, region_rt, created_at) VALUES (1, 'Admin KurbanTrack', 'admin@kurbantrack.id', '$2a$10$yjeeQvjzzSXAfTsRA4mYdOgpHcc5EK5KNBgLW5.a4HwxGycRLaqlS', 'admin', NULL, '2026-12-08 16:56:54.866586+07');
INSERT INTO public.users (id, name, email, password_hash, role, region_rt, created_at) VALUES (2, 'Koordinator Wilayah RT01', 'koor.rt01@kurbantrack.id', '$2a$10$bd2MG8x5pP60lkG6RLZCzuAifBKR8hxf5wFneiz5X6WtN6l.6Arku', 'koordinator_wilayah', 'RT01', '2026-12-08 16:56:55.073568+07');
INSERT INTO public.users (id, name, email, password_hash, role, region_rt, created_at) VALUES (3, 'Koordinator Wilayah RT02', 'koor.rt02@kurbantrack.id', '$2a$10$VIKJnt.XzYhyNCgbQJ0Mq.vNOZEX/rpl2.r7E7yfyC6wZfLPZLMNq', 'koordinator_wilayah', 'RT02', '2026-12-08 16:56:55.259339+07');
INSERT INTO public.users (id, name, email, password_hash, role, region_rt, created_at) VALUES (4, 'Panitia Distribusi RT01', 'panitia.rt01@kurbantrack.id', '$2a$10$.p9cQAZ3/V.0n983GpJ2iumj6/6PkSCrsaTXM0aZjUnEn70iOh7YK', 'panitia_distribusi', 'RT01', '2026-12-08 16:56:55.445136+07');


--
-- Data for Name: distributions; Type: TABLE DATA; Schema: public; Owner: student_task
--

INSERT INTO public.distributions (id, coupon_code, animal_id, coordinator_id, recipient_nik, recipient_name, recipient_rt, status, redeemed_at, created_at) VALUES (1, 'KBN-F0E9FDD03E28B865', 1, 2, '3578010101850001', 'Ahmad Fauzi', 'RT01', 'allocated', NULL, '2026-12-08 16:56:56.195666+07');
INSERT INTO public.distributions (id, coupon_code, animal_id, coordinator_id, recipient_nik, recipient_name, recipient_rt, status, redeemed_at, created_at) VALUES (2, 'KBN-BE39FA9960ECC2C0', 1, 2, '3578010101860002', 'Siti Aminah', 'RT01', 'redeemed', '2026-12-08 16:56:56.576541+07', '2026-12-08 16:56:56.260872+07');
INSERT INTO public.distributions (id, coupon_code, animal_id, coordinator_id, recipient_nik, recipient_name, recipient_rt, status, redeemed_at, created_at) VALUES (3, 'KBN-C2FB7FD6D9248A2C', 1, 2, '3578010101870003', 'Budi Santoso', 'RT01', 'cancelled', NULL, '2026-12-08 16:56:56.338361+07');


--
-- Data for Name: distribution_logs; Type: TABLE DATA; Schema: public; Owner: student_task
--

INSERT INTO public.distribution_logs (id, distribution_id, actor_id, from_status, to_status, note, created_at) VALUES (1, 1, 2, NULL, 'allocated', 'Alokasi kupon distribusi', '2026-12-08 16:56:56.195666+07');
INSERT INTO public.distribution_logs (id, distribution_id, actor_id, from_status, to_status, note, created_at) VALUES (2, 2, 2, NULL, 'allocated', 'Alokasi kupon distribusi', '2026-12-08 16:56:56.260872+07');
INSERT INTO public.distribution_logs (id, distribution_id, actor_id, from_status, to_status, note, created_at) VALUES (3, 3, 2, NULL, 'allocated', 'Alokasi kupon distribusi', '2026-12-08 16:56:56.338361+07');
INSERT INTO public.distribution_logs (id, distribution_id, actor_id, from_status, to_status, note, created_at) VALUES (4, 2, 4, 'allocated', 'redeemed', 'Penebusan kupon distribusi', '2026-12-08 16:56:56.575194+07');
INSERT INTO public.distribution_logs (id, distribution_id, actor_id, from_status, to_status, note, created_at) VALUES (5, 3, 2, 'allocated', 'cancelled', 'Pembatalan kupon distribusi', '2026-12-08 16:56:56.603075+07');


--
-- Name: animals_id_seq; Type: SEQUENCE SET; Schema: public; Owner: student_task
--

SELECT pg_catalog.setval('public.animals_id_seq', 3, true);


--
-- Name: distribution_logs_id_seq; Type: SEQUENCE SET; Schema: public; Owner: student_task
--

SELECT pg_catalog.setval('public.distribution_logs_id_seq', 5, true);


--
-- Name: distributions_id_seq; Type: SEQUENCE SET; Schema: public; Owner: student_task
--

SELECT pg_catalog.setval('public.distributions_id_seq', 3, true);


--
-- Name: users_id_seq; Type: SEQUENCE SET; Schema: public; Owner: student_task
--

SELECT pg_catalog.setval('public.users_id_seq', 4, true);


--
-- PostgreSQL database dump complete
--

COMMIT;

\unrestrict ou0mnFbxYKoVsNFzMw8UjlL2cQss5vCES8kswEgdDrKNSUubTZEYWeKCHZLLNX0

