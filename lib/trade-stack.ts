import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as apigw from 'aws-cdk-lib/aws-apigateway';
import * as path from 'path';
import * as iam from 'aws-cdk-lib/aws-iam';

export class TradeStack extends cdk.Stack {
    constructor(scope: Construct, id: string, props?: cdk.StackProps) {
        super(scope, id, props);

        // CDK parameters for SSM parameter names (defaults point to the
        // parameters you created: /singnal-trader/binance/... ). These allow
        // you to override the names at deploy time while keeping least-privilege
        // IAM grants in the template.
        const binKeyParam = new cdk.CfnParameter(this, 'BinKeyParamName', {
            type: 'String',
            default: '/singnal-trader/binance/api-key',
            description: 'SSM parameter name for Binance API key',
        });
        const binSecretParam = new cdk.CfnParameter(this, 'BinSecretParamName', {
            type: 'String',
            default: '/singnal-trader/binance/api-secret',
            description: 'SSM parameter name for Binance API secret',
        });


        // Simple Lambda function and API Gateway. Build `lambda-asset/bootstrap`
        // (Linux static) before deploying.
        const assetPath = path.join(__dirname, '..', 'lambda-asset');
        const fn = new lambda.Function(this, 'TradeFunction', {
            runtime: lambda.Runtime.PROVIDED_AL2023,
            handler: 'bootstrap',
            code: lambda.Code.fromAsset(assetPath),
            timeout: cdk.Duration.seconds(15),
            environment: {
                BINANCE_API_KEY_SSM: binKeyParam.valueAsString,
                BINANCE_API_SECRET_SSM: binSecretParam.valueAsString,
            },
        });

        fn.role?.attachInlinePolicy(new iam.Policy(this, 'LambdaSSMPolicy', {
            statements: [
                new iam.PolicyStatement({
                    actions: ['ssm:GetParameter', 'ssm:GetParameters'],
                    resources: [
                        cdk.Fn.sub('arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:parameter/${ParamName}', { ParamName: binKeyParam.valueAsString }),
                        cdk.Fn.sub('arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:parameter/${ParamName}', { ParamName: binSecretParam.valueAsString }),
                    ],
                }),
            ],
        }));

        // Grant Lambda permission to read the SSM parameters (least-privilege).
        // const ssmActions = ['ssm:GetParameter', 'ssm:GetParameters'];
        // const ssmResources: string[] = [];
        // ssmResources.push(cdk.Fn.sub('arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:parameter/${ParamName}', { ParamName: binKeyParam.valueAsString }));
        // ssmResources.push(cdk.Fn.sub('arn:${AWS::Partition}:ssm:${AWS::Region}:${AWS::AccountId}:parameter/${ParamName}', { ParamName: binSecretParam.valueAsString }));
        // fn.addToRolePolicy(new iam.PolicyStatement({ actions: ssmActions, resources: ssmResources }));

        // API Gateway REST API with /webhook POST
        const api = new apigw.LambdaRestApi(this, 'WebhookApi', {
            handler: fn,
            proxy: false,
            defaultCorsPreflightOptions: {
                allowOrigins: apigw.Cors.ALL_ORIGINS,
                allowMethods: apigw.Cors.ALL_METHODS,
            }
        });
        const webhook = api.root.addResource('webhook');
        webhook.addMethod('POST');

        const ipCondition = [
            "52.89.214.238/32",
            "34.212.75.30/32",
            "54.218.53.128/32",
            "52.32.178.7/32",
            "82.149.77.38/24",
        ];

        const ipPolicy = new iam.PolicyStatement({
            effect: iam.Effect.ALLOW,
            principals: [new iam.AnyPrincipal()],
            actions: ["execute-api:Invoke"],
            resources: ["*"], // you can also scope this tighter if you want
        });

        ipPolicy.addCondition("IpAddress", {
            "aws:SourceIp": ipCondition,
        });

        api.addToResourcePolicy(ipPolicy);

        new cdk.CfnOutput(this, 'WebhookUrl', { value: api.urlForPath('/webhook') });
    }
}
