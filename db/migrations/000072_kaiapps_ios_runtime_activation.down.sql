DO $$
BEGIN
    IF EXISTS (SELECT FROM public.kaiapps_ios_runtime_activations) THEN
        RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='staging activation history must be retained';
    END IF;
END;
$$;
DROP FUNCTION public.activate_kaiapps_ios_runtime(uuid,bigint,bigint,bigint,text,text,bytea,bytea);
DROP FUNCTION public.delivery_generation_replaced(uuid,bigint,uuid);
DROP TABLE public.kaiapps_ios_runtime_activations;
DROP FUNCTION public.register_delivery_generation_fence(uuid,bigint,uuid);
DROP TABLE public.application_delivery_generation_fences;
